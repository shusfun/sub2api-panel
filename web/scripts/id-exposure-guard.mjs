import ts from "typescript";

const EXEMPT_RE = /\bid-fallback-ok:\s*\S+/;
const ID_NAME_RE = /^(?:id|ID|gid|aid|uid|[a-zA-Z][a-zA-Z0-9_]*(?:_id|Id|ID))$/;
const HASH_PREFIX_RE = /#$/;
const ENTITY_PREFIX_RE = /(?:上游账号|渠道分组|API Key|用户|分组|账号|密钥|Key|计划|订阅|规则|订单)\s*#?$/;
const NON_DISPLAY_TEMPLATE_RE = /^(?:\/|https?:\/\/|ws:\/\/|wss:\/\/|url\(#)/;
const NON_DISPLAY_HASH_CONTEXT_RE = /(?:url\(|href=["']|xlink:href=["'])$/i;

function unwrapExpr(node) {
  let current = node;
  while (
    current &&
    (ts.isAsExpression(current) ||
      ts.isSatisfiesExpression(current) ||
      ts.isParenthesizedExpression(current) ||
      ts.isNonNullExpression(current))
  ) {
    current = current.expression;
  }
  return current;
}

function isApiOrRouteLiteral(text) {
  if (!text) return false;
  if (NON_DISPLAY_TEMPLATE_RE.test(text)) return true;
  if (/^\/admin\/|^\/api\//.test(text)) return true;
  return false;
}

/**
 * Checks whether an AST expression directly references an entity ID field/variable
 * (e.g. `row.id`, `row.user_id`, `accID`, `gid`, `String(row.id)`, `a ?? b`).
 * Does NOT flag display fields like `row.email`, `row.name`, `labels[id]`, or `idx + 1`.
 */
export function exprReferencesId(expr) {
  const node = unwrapExpr(expr);
  if (!node) return false;
  if (ts.isIdentifier(node)) {
    return ID_NAME_RE.test(node.text);
  }
  if (ts.isPropertyAccessExpression(node) || ts.isPropertyAccessChain(node)) {
    return ID_NAME_RE.test(node.name.text);
  }
  if (ts.isCallExpression(node)) {
    const callee = unwrapExpr(node.expression);
    if (ts.isIdentifier(callee) && (callee.text === "String" || callee.text === "Number")) {
      return node.arguments.length > 0 && exprReferencesId(node.arguments[0]);
    }
    return false;
  }
  if (ts.isBinaryExpression(node)) {
    const op = node.operatorToken.kind;
    if (op === ts.SyntaxKind.QuestionQuestionToken || op === ts.SyntaxKind.BarBarToken) {
      return exprReferencesId(node.left) || exprReferencesId(node.right);
    }
    return false;
  }
  if (ts.isConditionalExpression(node)) {
    return exprReferencesId(node.whenTrue) || exprReferencesId(node.whenFalse);
  }
  return false;
}

function hasExemptionComment(lines, lineNumber) {
  // Check same line (1-indexed -> lines[lineNumber - 1]) and immediately preceding line.
  const current = lines[lineNumber - 1] ?? "";
  if (EXEMPT_RE.test(current)) return true;
  const prev = lines[lineNumber - 2] ?? "";
  if (EXEMPT_RE.test(prev)) return true;
  return false;
}

function isObjectKeyOrCacheKeyContext(node) {
  // Skip template expressions passed as React `key={...}` or used as `new Map` / `Record` lookup keys.
  let cur = node.parent;
  while (cur && (ts.isParenthesizedExpression(cur) || ts.isAsExpression(cur))) {
    cur = cur.parent;
  }
  if (cur && ts.isJsxExpression(cur) && cur.parent && ts.isJsxAttribute(cur.parent)) {
    const attrName = cur.parent.name.getText();
    if (attrName === "key" || attrName === "id" || attrName === "htmlFor") return true;
  }
  if (cur && ts.isPropertyAssignment(cur)) {
    const propName = cur.name.getText();
    if (propName === "id" || propName === "key") return true;
  }
  return false;
}

function matchForbiddenPrefix(prefix) {
  if (!prefix) return null;
  if (NON_DISPLAY_HASH_CONTEXT_RE.test(prefix)) return null;
  const entityMatch = prefix.match(ENTITY_PREFIX_RE);
  if (entityMatch) return entityMatch[0].trim();
  if (HASH_PREFIX_RE.test(prefix)) return "#";
  return null;
}

/**
 * Scans a TypeScript/TSX source file for user-visible internal numeric ID interpolations
 * such as `#${row.id}`, `` `用户 ${row.user_id}` ``, `` `分组 ${group_id}` ``,
 * `` `上游账号 ${account_id}` ``, `#{row.id}`, or `"用户 #" + row.user_id`.
 *
 * Legitimate self-identifiers (e.g. cleanup task ID, order number) may be exempted with:
 *   `// id-fallback-ok: <理由>` on the same or immediately preceding line.
 */
export function scanIdExposureViolations(fileName, sourceText) {
  const isTsx = fileName.endsWith(".tsx");
  const ast = ts.createSourceFile(fileName, sourceText, ts.ScriptTarget.Latest, true, isTsx ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
  const lines = sourceText.split(/\r?\n/);
  const violations = [];

  const record = (node, snippet) => {
    const line = ast.getLineAndCharacterOfPosition(node.getStart(ast)).line + 1;
    if (hasExemptionComment(lines, line)) return;
    violations.push({
      line,
      message: `禁止在界面文本或无障碍属性中拼接内部数字 ID（${snippet}），请改用 entityLabel() 显示名称或「未知」；如确需展示自身编号，请在同行或上一行添加 // id-fallback-ok: <理由>`,
    });
  };

  const visit = node => {
    if (ts.isTemplateExpression(node) && !isObjectKeyOrCacheKeyContext(node)) {
      const headText = node.head.text;
      if (!isApiOrRouteLiteral(headText)) {
        let prevText = headText;
        for (const span of node.templateSpans) {
          const hit = matchForbiddenPrefix(prevText);
          if (hit && exprReferencesId(span.expression)) {
            record(span.expression, `${hit}\${${span.expression.getText(ast)}}`);
          }
          prevText = span.literal.text;
        }
      }
    } else if (
      ts.isBinaryExpression(node) &&
      node.operatorToken.kind === ts.SyntaxKind.PlusToken &&
      !isObjectKeyOrCacheKeyContext(node)
    ) {
      const left = unwrapExpr(node.left);
      if (left && ts.isStringLiteralLike(left) && !isApiOrRouteLiteral(left.text)) {
        const hit = matchForbiddenPrefix(left.text);
        if (hit && exprReferencesId(node.right)) {
          record(node.right, `${hit} + ${node.right.getText(ast)}`);
        }
      }
    } else if (isTsx && ts.isJsxExpression(node) && node.expression && node.parent && (ts.isJsxElement(node.parent) || ts.isJsxFragment(node.parent))) {
      const siblings = node.parent.children;
      const idx = siblings.indexOf(node);
      if (idx > 0) {
        const prev = siblings[idx - 1];
        if (ts.isJsxText(prev)) {
          const hit = matchForbiddenPrefix(prev.text);
          if (hit && exprReferencesId(node.expression)) {
            record(node.expression, `${hit}{${node.expression.getText(ast)}}`);
          }
        }
      }
    }
    ts.forEachChild(node, visit);
  };

  visit(ast);
  return violations;
}
