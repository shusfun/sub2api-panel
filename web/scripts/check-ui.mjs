import {readdirSync, readFileSync} from "node:fs";
import {createRequire} from "node:module";
import {join} from "node:path";
import {fileURLToPath} from "node:url";
import ts from "typescript";

// Use the CSS parser that Vite resolves under pnpm.
const require = createRequire(import.meta.url);
const postcss = createRequire(require.resolve("vite/package.json"))("postcss");
const config = JSON.parse(readFileSync(new URL("../ui-static.config.json", import.meta.url), "utf8"));
const root = fileURLToPath(new URL("../", import.meta.url));
const files = config.sources.flatMap(dir => readdirSync(join(root, dir), {recursive: true})
  .map(file => (dir + "/" + file).replaceAll("\\", "/"))
  .filter(file => /\.(css|tsx?)$/.test(file)));
const sources = files.map(file => ({file, text: readFileSync(join(root, file), "utf8")}));
const css = sources.filter(source => source.file.endsWith(".css"))
  .map(source => ({...source, ast: postcss.parse(source.text, {from: source.file})}));
const tokens = new Set();
for (const source of css) source.ast.walkDecls(/^--(?:weir|panel)-/, declaration => tokens.add(declaration.prop));

// 预扫描 src/ui/styles/*.css 中所有 .xxx-positioner 类名的数值 z-index（取最大声明值）
const MIN_POSITIONER_Z_INDEX = 51;
const POSITIONER_CLASS_RE = /^[a-zA-Z0-9_-]+-positioner$/;
const SUBJECT_POSITIONER_RE = /\.([a-zA-Z0-9_-]+-positioner)(?![\w-])/g;
const positionerZIndex = new Map();
for (const source of css) {
  if (!source.file.startsWith("src/ui/styles/")) continue;
  source.ast.walkRules(rule => {
    const matchedClasses = new Set();
    for (const selector of rule.selectors) {
      const subject = selector.trim().split(/[\s>+~]+/).pop() ?? "";
      for (const match of subject.matchAll(SUBJECT_POSITIONER_RE)) {
        matchedClasses.add(match[1]);
      }
    }
    if (matchedClasses.size === 0) return;
    rule.walkDecls("z-index", decl => {
      if (decl.parent !== rule) return;
      const value = decl.value.trim();
      if (!/^-?\d+(?:\.\d+)?$/.test(value)) return;
      const numeric = Number(value);
      for (const cls of matchedClasses) {
        const prev = positionerZIndex.get(cls);
        if (prev === undefined || numeric > prev) {
          positionerZIndex.set(cls, numeric);
        }
      }
    });
  });
}

const findings = [];
function report(file, line, message) {
  findings.push(file + ":" + line + " " + message);
}

const rawHtmlControls = new Set(["button", "details", "fieldset", "dialog", "table", "select", "textarea"]);
const deprecatedMoneyHelpers = new Set([
  "smartMoney",
  "currencyMoney",
  "preciseMoney",
  "usdSubDollar",
  "usdSubCent",
  "formatUserMoney",
  "formatUserMoneyMicros",
  "formatMicros",
  "moneyUSD",
  "formatPricePerMillion",
]);
const directPermissionHelpers = new Set(["canOperatorAt", "canOperatorAny"]);
const MAX_FEATURE_LINES = 600;
const VALID_COLUMN_WIDTHS = new Set(["primary", "text", "short", "status", "number", "time", "meter", "action"]);

function typeReferencesColumn(typeNode) {
  if (!typeNode) return false;
  if (ts.isTypeReferenceNode(typeNode) && typeNode.typeName.getText() === "Column") return true;
  let found = false;
  ts.forEachChild(typeNode, child => {
    if (!found && typeReferencesColumn(child)) found = true;
  });
  return found;
}

function unwrapExpr(node) {
  let current = node;
  while (
    current &&
    (ts.isAsExpression(current) || ts.isSatisfiesExpression(current) || ts.isParenthesizedExpression(current))
  ) {
    current = current.expression;
  }
  return current;
}

function checkColumnArray(expr, ast, file) {
  const unwrapped = unwrapExpr(expr);
  if (!unwrapped) return;
  if (ts.isConditionalExpression(unwrapped)) {
    checkColumnArray(unwrapped.whenTrue, ast, file);
    checkColumnArray(unwrapped.whenFalse, ast, file);
    return;
  }
  if (ts.isArrayLiteralExpression(unwrapped)) {
    for (const el of unwrapped.elements) {
      if (ts.isSpreadElement(el)) {
        const inner = unwrapExpr(el.expression);
        if (inner && ts.isConditionalExpression(inner)) {
          checkColumnArray(inner.whenTrue, ast, file);
          checkColumnArray(inner.whenFalse, ast, file);
        } else {
          checkColumnArray(el.expression, ast, file);
        }
        continue;
      }
      const obj = unwrapExpr(el);
      if (!obj || !ts.isObjectLiteralExpression(obj)) continue;
      const hasId = obj.properties.some(prop => ts.isPropertyAssignment(prop) && prop.name.getText(ast) === "id");
      const hasRender = obj.properties.some(prop => ts.isPropertyAssignment(prop) && prop.name.getText(ast) === "render");
      if (!hasId || !hasRender) continue;
      const idProp = obj.properties.find(prop => ts.isPropertyAssignment(prop) && prop.name.getText(ast) === "id");
      const colId = idProp && ts.isStringLiteralLike(idProp.initializer) ? idProp.initializer.text : "(unknown)";
      const widthProp = obj.properties.find(prop => ts.isPropertyAssignment(prop) && prop.name.getText(ast) === "width");
      const line = ast.getLineAndCharacterOfPosition(obj.getStart(ast)).line + 1;
      if (!widthProp) {
        report(file, line, `表格列 "${colId}" 缺少 width 宽度策略（可选：${[...VALID_COLUMN_WIDTHS].join(" | ")}）`);
        continue;
      }
      const widthVal = unwrapExpr(widthProp.initializer);
      if (!widthVal || !ts.isStringLiteralLike(widthVal) || !VALID_COLUMN_WIDTHS.has(widthVal.text)) {
        report(file, line, `表格列 "${colId}" 的 width 值非法，可选：${[...VALID_COLUMN_WIDTHS].join(" | ")}`);
      }
    }
  }
}

for (const {file, text} of sources) {
  for (const match of text.matchAll(/var\(\s*(--(?:weir|panel)-[\w-]+)/g)) {
    if (!tokens.has(match[1])) report(file, text.slice(0, match.index).split("\n").length, "未定义 token " + match[1]);
  }
  if (file.endsWith(".tsx") && /<select[\s>]/.test(text)) {
    report(file, 1, "禁止使用原生 <select>，请统一使用基于 Base UI 的自定义 Select 组件");
  }

  // 检查 src/ui/ 严禁反向导入 features/ 或 app/，并校验 *.Positioner 的 *-positioner 类名与 z-index
  if (file.startsWith("src/ui/") && /\.(tsx?)$/.test(file)) {
    const isUiTsx = file.endsWith(".tsx");
    const ast = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, isUiTsx ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
    const collectClassTokens = (node, out) => {
      if (ts.isStringLiteralLike(node) || ts.isTemplateLiteralToken(node)) {
        for (const token of node.text.split(/\s+/)) {
          if (token) out.push(token);
        }
      }
      ts.forEachChild(node, child => collectClassTokens(child, out));
    };
    const checkUiNode = node => {
      if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier && ts.isStringLiteral(node.moduleSpecifier)) {
        const spec = node.moduleSpecifier.text;
        if (/^@\/(?:features|app)(?:\/|$)/.test(spec) || /(?:^|\/)(?:features|app)(?:\/|$)/.test(spec)) {
          const line = ast.getLineAndCharacterOfPosition(node.getStart(ast)).line + 1;
          report(file, line, `src/ui/ 禁止反向导入 ${spec}`);
        }
      }
      if (file === "src/ui/data/remote-table.tsx" && ts.isIdentifier(node) && node.text === "loadPage") {
        const line = ast.getLineAndCharacterOfPosition(node.getStart(ast)).line + 1;
        report(file, line, "RemoteTable 禁止提供 loadPage 第二分页路径，请统一返回 platform.PageResult");
      }
      if (isUiTsx && (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node))) {
        const tag = node.tagName.getText(ast);
        if (tag.endsWith(".Positioner")) {
          const line = ast.getLineAndCharacterOfPosition(node.getStart(ast)).line + 1;
          const classAttr = node.attributes.properties.find(
            prop => ts.isJsxAttribute(prop) && prop.name.getText(ast) === "className",
          );
          const classTokens = [];
          if (classAttr?.initializer) {
            collectClassTokens(classAttr.initializer, classTokens);
          }
          const positionerClasses = [...new Set(classTokens.filter(cls => POSITIONER_CLASS_RE.test(cls)))];
          if (positionerClasses.length === 0) {
            report(file, line, `<${tag}> 的 className 必须包含至少一个已在 src/ui/styles/*.css 定义且 z-index > ${MIN_POSITIONER_Z_INDEX} 的 *-positioner 类名`);
          } else {
            for (const cls of positionerClasses) {
              const zIndex = positionerZIndex.get(cls);
              if (zIndex === undefined) {
                report(file, line, `<${tag}> 使用的 .${cls} 未在 src/ui/styles/*.css 中定义或未显式声明数值 z-index`);
              } else if (zIndex <= MIN_POSITIONER_Z_INDEX) {
                report(file, line, `<${tag}> 使用的 .${cls} 的 z-index=${zIndex} 必须严格大于 ${MIN_POSITIONER_Z_INDEX}（高于 .overlay）`);
              }
            }
          }
        }
      }
      ts.forEachChild(node, checkUiNode);
    };
    checkUiNode(ast);
  }

  // 检查 src/features/ 下单个 .tsx 文件行数 <= 600
  if (file.startsWith("src/features/") && file.endsWith(".tsx")) {
    const lineCount = text.split(/\r?\n/).length;
    if (lineCount > MAX_FEATURE_LINES) {
      report(file, lineCount, `业务组件文件共 ${lineCount} 行，超过上限 ${MAX_FEATURE_LINES} 行，请按职责拆分子文件`);
    }
  }

  if (!/\.(tsx?)$/.test(file) || file.startsWith("src/ui/")) continue;
  const isTsx = file.endsWith(".tsx");
  const isLoginFile = file.startsWith("src/features/public/login/");
  const ast = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, isTsx ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
  const fail = (node, message) => report(file, ast.getLineAndCharacterOfPosition(node.getStart(ast)).line + 1, message);

  function checkClasses(node) {
    if (ts.isStringLiteralLike(node) || ts.isTemplateLiteralToken(node)) {
      for (const name of node.text.split(/\s+/)) {
        if (/\[[^\]]+\]/.test(name)) fail(node, "页面样式使用了任意值或任意选择器 " + name);
      }
    }
    ts.forEachChild(node, checkClasses);
  }

  function getAttrString(attrs, attrName) {
    for (const prop of attrs.properties) {
      if (!ts.isJsxAttribute(prop) || prop.name.getText(ast) !== attrName || !prop.initializer) continue;
      if (ts.isStringLiteral(prop.initializer)) return prop.initializer.text;
      if (ts.isJsxExpression(prop.initializer) && prop.initializer.expression && ts.isStringLiteralLike(prop.initializer.expression)) {
        return prop.initializer.expression.text;
      }
    }
    return undefined;
  }

  function visit(node) {
    if (ts.isVariableDeclaration(node) && node.initializer && typeReferencesColumn(node.type)) {
      checkColumnArray(node.initializer, ast, file);
    } else if (
      ts.isCallExpression(node) &&
      node.expression.getText(ast) === "useMemo" &&
      node.typeArguments?.some(typeReferencesColumn) &&
      node.arguments.length > 0
    ) {
      const fn = unwrapExpr(node.arguments[0]);
      if (fn && ts.isArrowFunction(fn)) {
        if (ts.isBlock(fn.body)) {
          for (const stmt of fn.body.statements) {
            if (ts.isReturnStatement(stmt) && stmt.expression) checkColumnArray(stmt.expression, ast, file);
          }
        } else {
          checkColumnArray(fn.body, ast, file);
        }
      }
    } else if (
      isTsx &&
      ts.isJsxAttribute(node) &&
      node.name.getText(ast) === "columns" &&
      node.initializer &&
      ts.isJsxExpression(node.initializer) &&
      node.initializer.expression
    ) {
      checkColumnArray(node.initializer.expression, ast, file);
    }
    if (
      ts.isPropertyAccessExpression(node) &&
      node.name.text === "admin" &&
      ts.isIdentifier(node.expression) &&
      node.expression.text === "session"
    ) {
      fail(node, "禁止使用 session.admin 判断权限，请改用 page-permissions.ts / canOperatorAt / canOperatorAny");
    }
    if (
      ts.isElementAccessExpression(node) &&
      ts.isIdentifier(node.expression) &&
      node.expression.text === "session" &&
      ts.isStringLiteralLike(node.argumentExpression) &&
      node.argumentExpression.text === "admin"
    ) {
      fail(node, "禁止使用 session[\"admin\"] 判断权限，请改用 page-permissions.ts / canOperatorAt / canOperatorAny");
    }
    if (ts.isIdentifier(node)) {
      if (deprecatedMoneyHelpers.has(node.text)) {
        fail(node, `禁止使用已废弃的金额格式函数 ${node.text}，请统一使用 money 或 moneyMicros (@/lib/money)`);
      }
      if (file.startsWith("src/features/") && directPermissionHelpers.has(node.text)) {
        fail(node, `业务页面禁止直接调用 ${node.text}，请统一经 page-permissions.ts / page-access.tsx (usePageAccess / canActionAt / canActionAny)`);
      }
      if (node.text === "AuthParallaxShell") {
        fail(node, "禁止引入 AuthParallaxShell（认证页禁止保留全屏持续重绘 Canvas/WebGL 动画）");
      } else if (isLoginFile && /auth[-_]?parallax/i.test(node.text)) {
        fail(node, `认证页禁止引用 ${node.text}（禁止回退 auth-parallax 动画壳）`);
      }
    }
    if (
      file !== "src/lib/money.ts" &&
      ts.isNewExpression(node) &&
      ts.isPropertyAccessExpression(node.expression) &&
      node.expression.expression.getText(ast) === "Intl" &&
      node.expression.name.text === "NumberFormat" &&
      node.arguments?.[1] &&
      ts.isObjectLiteralExpression(node.arguments[1]) &&
      node.arguments[1].properties.some(
        p => ts.isPropertyAssignment(p) && (
          (p.name.getText(ast) === "style" && ts.isStringLiteralLike(p.initializer) && p.initializer.text === "currency") ||
          p.name.getText(ast) === "currency"
        ),
      )
    ) {
      fail(node, "禁止在业务代码自定义货币 Intl.NumberFormat，请统一使用 money 或 moneyMicros (@/lib/money)");
    }
    if (
      file !== "src/lib/money.ts" &&
      (ts.isTemplateHead(node) || ts.isTemplateMiddle(node)) &&
      node.text.endsWith("$")
    ) {
      fail(node, "禁止在业务代码中手工拼接 $ 金额格式，请统一使用 money 或 moneyMicros (@/lib/money)");
    }
    if (
      file !== "src/lib/money.ts" &&
      ts.isBinaryExpression(node) &&
      node.operatorToken.kind === ts.SyntaxKind.PlusToken
    ) {
      const hasDollarPrefix = expr => {
        const u = unwrapExpr(expr);
        if (!u) return false;
        if (ts.isStringLiteralLike(u) && (u.text === "$" || u.text === "-$")) return true;
        if (ts.isConditionalExpression(u)) return hasDollarPrefix(u.whenTrue) || hasDollarPrefix(u.whenFalse);
        return false;
      };
      if (hasDollarPrefix(node.left)) {
        fail(node, "禁止在业务代码中手工拼接 $ 金额格式，请统一使用 money 或 moneyMicros (@/lib/money)");
      }
    }
    if (
      file !== "src/lib/money.ts" &&
      ts.isCallExpression(node) &&
      ts.isPropertyAccessExpression(node.expression) &&
      node.expression.name.text === "toFixed"
    ) {
      const parent = node.parent;
      const inDollarTemplate =
        parent &&
        ts.isTemplateSpan(parent) &&
        parent.parent &&
        ts.isTemplateExpression(parent.parent) &&
        (parent.parent.head.text.includes("$") ||
          parent.parent.templateSpans.some(span => span.literal.text.includes("$")));
      const inDollarConcat =
        parent &&
        ts.isBinaryExpression(parent) &&
        parent.operatorToken.kind === ts.SyntaxKind.PlusToken &&
        parent.right === node &&
        ts.isStringLiteralLike(unwrapExpr(parent.left)) &&
        unwrapExpr(parent.left).text.includes("$");
      if (inDollarTemplate || inDollarConcat) {
        fail(node, "禁止使用 toFixed 手工拼接金额，请统一使用 money 或 moneyMicros (@/lib/money)");
      }
    }
    if (isLoginFile && ts.isCallExpression(node)) {
      const expr = node.expression;
      const isGetContext =
        (ts.isPropertyAccessExpression(expr) && expr.name.text === "getContext") ||
        (ts.isElementAccessExpression(expr) &&
          ts.isStringLiteralLike(expr.argumentExpression) &&
          expr.argumentExpression.text === "getContext");
      if (isGetContext && node.arguments.length > 0) {
        const firstArg = node.arguments[0];
        if (ts.isStringLiteralLike(firstArg) && /^(?:experimental-)?webgl2?$/i.test(firstArg.text)) {
          fail(node, `认证页禁止调用 getContext("${firstArg.text}")（禁止保留 WebGL 动画）`);
        }
      }
    }
    if (ts.isImportSpecifier(node)) {
      if (node.name.text === "EyeOff") {
        fail(node, "禁止导入 EyeOff 双图标硬切，请使用 PasswordInput 或 EyeMorphIcon");
      }
      if (node.name.text === "PanelLeftClose" || node.name.text === "PanelLeftOpen") {
        fail(node, `禁止导入 ${node.name.text} 双图标硬切，请使用 SidebarToggleMorphIcon`);
      }
    }
    if (ts.isStringLiteralLike(node) || ts.isTemplateLiteralToken(node) || ts.isJsxText(node)) {
      if (node.text.includes("US$")) {
        fail(node, "禁止使用 US$ 字面量，请统一使用单一美元格式 $");
      }
      const forbiddenAuthRef = node.text.match(/AuthParallaxShell|auth-cloud-gl|auth-sword-canvas/);
      if (forbiddenAuthRef) {
        fail(node, `禁止引用 ${forbiddenAuthRef[0]}（认证页禁止保留全屏持续重绘 Canvas/WebGL 动画）`);
      }
      if (isLoginFile && /auth-parallax/i.test(node.text)) {
        fail(node, "认证页禁止引用 auth-parallax（禁止回退视差动画）");
      }
    }
    if (isTsx && ts.isJsxAttribute(node)) {
      if (node.name.getText(ast) === "style") fail(node, "页面内联样式应由公共组件解释");
      if (node.name.getText(ast) === "className" && node.initializer) checkClasses(node.initializer);
    }
    if (isTsx && (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node))) {
      const tag = node.tagName.getText(ast);
      if (tag === "style") fail(node, "页面不能注入样式表");
      if (isLoginFile && tag === "canvas") {
        fail(node, "认证页禁止使用 <canvas>（禁止保留持续重绘 Canvas/WebGL 动画）");
      }
      if (rawHtmlControls.has(tag)) {
        fail(node, `页面禁止直接使用原生 <${tag}>，请使用 src/ui/ 公共组件`);
      }
      if (tag === "input") {
        fail(node, "页面禁止直接使用原生 <input>，请使用 Input / PasswordInput / FilePicker / Checkbox");
      }
      if (tag === "RemoteTable") {
        for (const prop of node.attributes.properties) {
          if (ts.isJsxAttribute(prop) && prop.name.getText(ast) === "loadPage") {
            fail(prop, "RemoteTable 禁止传入 loadPage 属性，请统一使用 platform.PageResult 分页契约");
          }
          if (ts.isJsxAttribute(prop) && prop.name.getText(ast) === "selection" && prop.initializer) {
            const expr = ts.isJsxExpression(prop.initializer) ? unwrapExpr(prop.initializer.expression) : undefined;
            const isPermissionGated =
              expr &&
              ts.isConditionalExpression(expr) &&
              ts.isIdentifier(unwrapExpr(expr.whenFalse)) &&
              unwrapExpr(expr.whenFalse).text === "undefined" &&
              /\bcan[A-Z]\w*/.test(expr.condition.getText(ast));
            if (!isPermissionGated) {
              fail(prop, "RemoteTable 的 selection 必须按写权限条件渲染（例如 selection={canWrite ? {...} : undefined}），禁止向只读角色显示勾选框");
            }
          }
        }
      }
      if (tag === "Input") {
        const inputType = getAttrString(node.attributes, "type");
        if (inputType === "password") fail(node, "禁止 <Input type=\"password\">，请统一使用 PasswordInput");
        if (inputType === "file") fail(node, "禁止 <Input type=\"file\">，请统一使用 FilePicker");
      }
    }
    ts.forEachChild(node, visit);
  }
  visit(ast);
}

const protectedSelectors = [
  /\.weir-(?:button|hold-button|input|input-shell|field-control|switch|checkbox|segmented|tabs|savebar|file-picker|tag-box|toast)(?:\W|$)/,
  /\.swift-(?:row|group|disclosure|choice-card|choice-grid)(?:\W|$)/,
  /\.(?:form-(?:actions|section|grid|fields)|overlay|entity-card|stage-(?:shell|stack|panel))(?:\W|$)/,
  /\[data-slot\s*=\s*['"]?(?:table|button|input|input-shell|select|form)(?:[-'"\]]|$)/,
];

for (const {file, ast} of css) {
  ast.walkDecls(decl => {
    // 检查硬编码偶数 px（跳过 0px、1px、2px 细描边/焦点与负偏移或媒体查询外值）
    for (const m of decl.value.matchAll(/(?<![\d.-])(\d+)px\b/g)) {
      const n = Number(m[1]);
      if (n >= 4 && n % 2 === 0) {
        report(file, decl.source.start.line, `样式使用了偶数像素值 ${n}px（请改用奇数刻度或语义变量）`);
      }
    }
  });
  if (file.startsWith("src/ui/styles/")) continue;
  ast.walkRules(rule => {
    if (protectedSelectors.some(pattern => pattern.test(rule.selector))) {
      report(file, rule.source.start.line, "应用样式覆盖公共控件 " + rule.selector);
    }
    const forbiddenAuthSelector = rule.selector.match(/auth-cloud-gl|auth-sword-canvas/);
    if (forbiddenAuthSelector) {
      report(file, rule.source.start.line, `禁止引用 ${forbiddenAuthSelector[0]}（认证页禁止保留全屏持续重绘 Canvas/WebGL 动画）`);
    }
  });
}

for (const contract of config.layoutContracts ?? []) {
  const source = css.find(source => source.file === contract.file);
  const declarations = new Map();
  let line = 1;
  source?.ast.walkRules(rule => {
    let parent = rule.parent;
    while (parent) {
      if (parent.type === "atrule" && (parent.name === "media" || parent.name === "container")) return;
      parent = parent.parent;
    }
    if (!rule.selectors.includes(contract.selector)) return;
    line = rule.source.start.line;
    rule.walkDecls(declaration => declarations.set(declaration.prop, declaration.value));
  });
  for (const [property, value] of Object.entries(contract.declarations)) {
    if (declarations.get(property) !== value) {
      report(contract.file, line, `布局约束 ${contract.selector} 需要 ${property}: ${value}`);
    }
  }
}

if (findings.length) {
  console.error(findings.join("\n"));
  process.exitCode = 1;
} else {
  console.log("界面静态检查通过，已扫描 " + sources.length + " 个源码文件。");
}
