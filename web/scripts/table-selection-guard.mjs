import ts from "typescript";

export function unwrapExpr(node) {
  let current = node;
  while (
    current &&
    (ts.isAsExpression(current) || ts.isSatisfiesExpression(current) || ts.isParenthesizedExpression(current))
  ) {
    current = current.expression;
  }
  return current;
}

const PERMISSION_IDENT_RE = /\bcan[A-Z]\w*/;

function containsPermissionRef(node, ast) {
  let found = false;
  const walk = current => {
    if (found || !current) return;
    if (ts.isIdentifier(current) && PERMISSION_IDENT_RE.test(current.text)) {
      found = true;
      return;
    }
    ts.forEachChild(current, walk);
  };
  walk(node);
  return found;
}

function isObjectPermissionGated(obj, ast) {
  if (!obj || !ts.isObjectLiteralExpression(obj)) return false;
  for (const prop of obj.properties) {
    if (ts.isShorthandPropertyAssignment(prop) && prop.name.text === "canSelectRow") {
      return true;
    }
    if (ts.isPropertyAssignment(prop) && prop.name.getText(ast) === "canSelectRow") {
      const val = unwrapExpr(prop.initializer);
      if (!val) return false;
      if (val.kind === ts.SyntaxKind.TrueKeyword || val.kind === ts.SyntaxKind.FalseKeyword) {
        return false;
      }
      if (ts.isArrowFunction(val) || ts.isFunctionExpression(val)) {
        const body = unwrapExpr(val.body);
        if (body && (body.kind === ts.SyntaxKind.TrueKeyword || body.kind === ts.SyntaxKind.FalseKeyword)) {
          return false;
        }
        return containsPermissionRef(body, ast);
      }
      return containsPermissionRef(val, ast);
    }
  }
  return false;
}

/**
 * Checks whether a RemoteTable/DataTable `selection` attribute expression is gated
 * by write permissions, either via:
 *   1. conditional expression: `canX ? {...} : undefined`
 *   2. per-row predicate: `{..., canSelectRow: canSelectFn}` (referencing `can*`)
 */
export function isPermissionGatedSelection(expr, ast) {
  const unwrapped = unwrapExpr(expr);
  if (!unwrapped) return false;
  if (
    ts.isConditionalExpression(unwrapped) &&
    ts.isIdentifier(unwrapExpr(unwrapped.whenFalse)) &&
    unwrapExpr(unwrapped.whenFalse).text === "undefined" &&
    PERMISSION_IDENT_RE.test(unwrapped.condition.getText(ast))
  ) {
    return true;
  }
  if (isObjectPermissionGated(unwrapped, ast)) {
    return true;
  }
  return false;
}

export function scanTableSelectionViolations(fileName, sourceText) {
  const ast = ts.createSourceFile(fileName, sourceText, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const violations = [];
  const visit = node => {
    if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
      const tag = node.tagName.getText(ast);
      if (tag === "RemoteTable" || tag === "DataTable") {
        for (const prop of node.attributes.properties) {
          if (ts.isJsxAttribute(prop) && prop.name.getText(ast) === "selection" && prop.initializer) {
            const expr = ts.isJsxExpression(prop.initializer) ? unwrapExpr(prop.initializer.expression) : undefined;
            if (!isPermissionGatedSelection(expr, ast)) {
              const line = ast.getLineAndCharacterOfPosition(prop.getStart(ast)).line + 1;
              violations.push({
                tag,
                line,
                message: `${tag} 的 selection 必须按写权限条件渲染（例如 selection={canWrite ? {...} : undefined} 或 selection={{..., canSelectRow: canSelectFn}}），禁止向只读角色显示勾选框`,
              });
            }
          }
        }
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(ast);
  return violations;
}
