import type {ReactNode} from "react";
import {
  parseSafeRichBlocks,
  type SafeInlineNode,
  type SafeRichBlock,
} from "../auth/logic";

function renderInline(nodes: readonly SafeInlineNode[], keyPrefix: string): ReactNode[] {
  return nodes.map((node, idx) => {
    const key = `${keyPrefix}-${idx}`;
    switch (node.type) {
      case "text":
        return <span key={key}>{node.text}</span>;
      case "strong":
        return <strong key={key}>{renderInline(node.children, key)}</strong>;
      case "em":
        return <em key={key}>{renderInline(node.children, key)}</em>;
      case "code":
        return <code key={key}>{node.text}</code>;
      case "link": {
        const external = /^https?:\/\//i.test(node.href);
        return (
          <a
            key={key}
            href={node.href}
            target={external ? "_blank" : undefined}
            rel={external ? "noopener noreferrer" : undefined}
          >
            {renderInline(node.children, key)}
          </a>
        );
      }
    }
  });
}

function renderBlock(block: SafeRichBlock, idx: number): ReactNode {
  const key = `b-${idx}`;
  switch (block.type) {
    case "heading": {
      const content = renderInline(block.children, key);
      if (block.level === 1) return <h1 key={key}>{content}</h1>;
      if (block.level === 2) return <h2 key={key}>{content}</h2>;
      if (block.level === 3) return <h3 key={key}>{content}</h3>;
      return <h4 key={key}>{content}</h4>;
    }
    case "paragraph":
      return <p key={key}>{renderInline(block.children, key)}</p>;
    case "quote":
      return <blockquote key={key}>{renderInline(block.children, key)}</blockquote>;
    case "code":
      return (
        <pre key={key}>
          <code>{block.text}</code>
        </pre>
      );
    case "hr":
      return <hr key={key} />;
    case "list":
      return block.ordered ? (
        <ol key={key}>
          {block.items.map((item, itemIdx) => (
            <li key={`${key}-li-${itemIdx}`}>{renderInline(item, `${key}-li-${itemIdx}`)}</li>
          ))}
        </ol>
      ) : (
        <ul key={key}>
          {block.items.map((item, itemIdx) => (
            <li key={`${key}-li-${itemIdx}`}>{renderInline(item, `${key}-li-${itemIdx}`)}</li>
          ))}
        </ul>
      );
  }
}

export function SafeRichContent({
  content,
  mode,
}: {
  content: string;
  mode: "markdown" | "html";
}) {
  const blocks = parseSafeRichBlocks(content, mode);
  if (blocks.length === 0) return null;
  return <div className="standalone-rich-content">{blocks.map(renderBlock)}</div>;
}
