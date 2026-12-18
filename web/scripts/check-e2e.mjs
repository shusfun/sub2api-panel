import {existsSync, readdirSync, readFileSync} from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import ts from "typescript";

const WEB_ROOT = fileURLToPath(new URL("../", import.meta.url));
const E2E_DIR = path.join(WEB_ROOT, "e2e");

const EVALUATE_METHODS = new Set(["evaluate", "evaluateAll", "evaluateHandle", "$eval", "$$eval"]);
const ALLOW_WAIT_COMMENT_RE = /\/\/\s*e2e-allow-wait:\s*\S+/;
const REQUIRED_LANE_CALLS = [
  "humanModelSelect",
  "humanSelect",
  "scrollDialogAndAssert",
  "assertBackNavigationNoReload",
];
const laneCalls = new Set();
let withSlowNetworkCallCount = 0;

const findings = [];

function report(relFile, line, message) {
  findings.push(`${relFile}:${line} ${message}`);
}

function getLine(ast, pos) {
  return ast.getLineAndCharacterOfPosition(pos).line + 1;
}

function getPropertyName(expr) {
  if (ts.isPropertyAccessExpression(expr)) {
    return expr.name.text;
  }
  if (ts.isElementAccessExpression(expr) && ts.isStringLiteralLike(expr.argumentExpression)) {
    return expr.argumentExpression.text;
  }
  if (ts.isIdentifier(expr)) {
    return expr.text;
  }
  return null;
}

function collectAllowedWaitLines(text, ast) {
  const allowedLines = new Set();
  const seen = new Set();
  const recordRanges = ranges => {
    if (!ranges) return;
    for (const range of ranges) {
      if (seen.has(range.pos)) continue;
      seen.add(range.pos);
      if (range.kind !== ts.SyntaxKind.SingleLineCommentTrivia) continue;
      const commentText = text.slice(range.pos, range.end);
      if (ALLOW_WAIT_COMMENT_RE.test(commentText)) {
        const line = getLine(ast, range.pos);
        allowedLines.add(line);
        allowedLines.add(line + 1);
      }
    }
  };
  const visitComments = node => {
    recordRanges(ts.getLeadingCommentRanges(text, node.pos));
    recordRanges(ts.getTrailingCommentRanges(text, node.end));
    ts.forEachChild(node, visitComments);
  };
  visitComments(ast);
  return allowedLines;
}

function inspectFile(absPath, relFile) {
  const text = readFileSync(absPath, "utf8");
  const ast = ts.createSourceFile(relFile, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
  const allowedWaitLines = collectAllowedWaitLines(text, ast);
  const isLaneFile = /^e2e\/lanes\/[^/]+\.mjs$/.test(relFile) && relFile !== "e2e/lanes/_helpers.mjs";

  function scanEvaluateBody(node) {
    if (ts.isCallExpression(node)) {
      const name = getPropertyName(node.expression);
      if (name === "click") {
        report(relFile, getLine(ast, node.getStart(ast)), "禁止在 .evaluate 内调用 .click()");
      }
      if (name === "dispatchEvent") {
        report(relFile, getLine(ast, node.getStart(ast)), "禁止在 .evaluate 内调用 dispatchEvent(");
      }
    }
    if ((ts.isStringLiteralLike(node) || ts.isTemplateLiteralToken(node)) && /\.click\s*\(/.test(node.text)) {
      report(relFile, getLine(ast, node.getStart(ast)), "禁止在 .evaluate 字符串脚本内调用 .click()");
    }
    ts.forEachChild(node, scanEvaluateBody);
  }

  function visit(node) {
    if (ts.isIdentifier(node) && node.text === "_valueTracker") {
      report(relFile, getLine(ast, node.getStart(ast)), "禁止使用 _valueTracker 绕过真实输入");
    }

    if ((ts.isStringLiteralLike(node) || ts.isTemplateLiteralToken(node)) && node.text.includes("_valueTracker")) {
      report(relFile, getLine(ast, node.getStart(ast)), "禁止引用 _valueTracker");
    }

    if (ts.isPropertyAccessExpression(node) || ts.isElementAccessExpression(node)) {
      const leftName = getPropertyName(node.expression);
      const rightName = getPropertyName(node);
      if (leftName === "test" && rightName === "skip") {
        report(relFile, getLine(ast, node.getStart(ast)), "禁止使用 test.skip 跳过用例");
      }
    }

    if (ts.isCallExpression(node)) {
      const calleeName = getPropertyName(node.expression);
      if (isLaneFile && calleeName && REQUIRED_LANE_CALLS.includes(calleeName)) {
        laneCalls.add(calleeName);
      }
      if (calleeName === "withSlowNetwork") {
        withSlowNetworkCallCount += 1;
      }
      if (calleeName === "dispatchEvent") {
        report(relFile, getLine(ast, node.getStart(ast)), "禁止调用 dispatchEvent( 伪造交互");
      }
      if (calleeName === "waitForTimeout" || calleeName === "setTimeout") {
        const line = getLine(ast, node.getStart(ast));
        if (!allowedWaitLines.has(line)) {
          report(relFile, line, `禁止未附 // e2e-allow-wait: <原因> 白名单注释的 ${calleeName}(`);
        }
      }
      if (calleeName && EVALUATE_METHODS.has(calleeName)) {
        for (const arg of node.arguments) {
          scanEvaluateBody(arg);
        }
      }
    }

    ts.forEachChild(node, visit);
  }

  visit(ast);
}

if (!existsSync(E2E_DIR)) {
  console.error("e2e 目录不存在: " + E2E_DIR);
  process.exit(1);
}

const files = readdirSync(E2E_DIR, {recursive: true})
  .map(entry => String(entry).replaceAll("\\", "/"))
  .filter(rel => rel.endsWith(".mjs"))
  .sort();

for (const rel of files) {
  inspectFile(path.join(E2E_DIR, rel), `e2e/${rel}`);
}

for (const helperName of REQUIRED_LANE_CALLS) {
  if (!laneCalls.has(helperName)) {
    report("e2e/lanes", 1, `泳道文件集合缺少核心能力实际调用: ${helperName}()`);
  }
}
if (withSlowNetworkCallCount < 1) {
  report("e2e/lanes", 1, "e2e/core/human.mjs 中的 withSlowNetwork 在 e2e/ 内至少需要被实际调用 1 次（非仅定义）");
}

if (findings.length > 0) {
  console.error(findings.join("\n"));
  process.exit(1);
}

console.log(`E2E 反敷衍静态检查通过，已扫描 ${files.length} 个脚本文件。`);
