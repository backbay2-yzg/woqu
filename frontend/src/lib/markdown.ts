import type { TipTapJSON } from '@/types';

const SAFE_URL_RE = /^(https?:\/\/|\/(?!\/)|\.{1,2}\/|#|mailto:)/i;
const SAFE_DATA_IMAGE_RE = /^data:image\/(png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=\s]+$/i;
const CONTROL_CHAR_RE = /[\u0000-\u001F\u007F]/;

export function isSafeHref(href: string): boolean {
  const trimmed = href.trim();
  if (!trimmed || CONTROL_CHAR_RE.test(trimmed)) return false;
  // Strip any whitespace/control chars defensively before checking scheme
  const normalized = trimmed.replace(/[\u0000-\u0020\u007F]+/g, '');
  if (!normalized) return false;
  if (/^(javascript|vbscript|data):/i.test(normalized)) return false;
  return SAFE_URL_RE.test(trimmed);
}

export function isSafeImageSrc(src: string): boolean {
  const trimmed = src.trim();
  if (!trimmed || CONTROL_CHAR_RE.test(trimmed)) return false;
  if (isSafeHref(trimmed)) return true;
  return SAFE_DATA_IMAGE_RE.test(trimmed);
}

function makeTextNode(
  text: string,
  marks?: Array<{ type: string; attrs?: Record<string, unknown> }>,
): TipTapJSON | null {
  if (!text) return null;
  return marks && marks.length > 0 ? { type: 'text', text, marks } : { type: 'text', text };
}

function makeParagraph(inlineText: string): TipTapJSON {
  const content = parseInlineMarkdownToTipTap(inlineText);
  return content.length > 0 ? { type: 'paragraph', content } : { type: 'paragraph' };
}

function splitPipeRow(line: string): string[] {
  const trimmed = line.trim().replace(/^\|/, '').replace(/\|$/, '').trim();
  if (!trimmed) return [];
  return line
    .trim()
    .replace(/^\|/, '')
    .replace(/\|$/, '')
    .split('|')
    .map((cell) => cell.trim());
}

function isTableSeparatorRow(line: string): boolean {
  const t = line.trim();
  if (!t.includes('|') || !t.includes('---')) return false;
  const cells = splitPipeRow(t);
  return cells.length > 0 && cells.every((c) => /^:?-{3,}:?$/.test(c));
}

export function parseInlineMarkdownToTipTap(text: string): TipTapJSON[] {
  if (!text) return [];

  const nodes: TipTapJSON[] = [];
  let rest = text;

  const pushPlain = (plain: string) => {
    if (!plain) return;
    const last = nodes[nodes.length - 1];
    if (last && last.type === 'text' && (!last.marks || last.marks.length === 0)) {
      last.text = (last.text || '') + plain;
      return;
    }
    const node = makeTextNode(plain);
    if (node) nodes.push(node);
  };

  while (rest.length > 0) {
    // Inline code `...`
    if (rest.startsWith('`')) {
      const end = rest.indexOf('`', 1);
      if (end > 0) {
        const codeText = rest.slice(1, end);
        const node = makeTextNode(codeText, [{ type: 'code' }]);
        if (node) nodes.push(node);
        rest = rest.slice(end + 1);
        continue;
      }
    }

    // Bold **...** or __...__
    if (rest.startsWith('**') || rest.startsWith('__')) {
      const delim = rest.slice(0, 2);
      const end = rest.indexOf(delim, 2);
      if (end > 2) {
        const boldText = rest.slice(2, end);
        const node = makeTextNode(boldText, [{ type: 'bold' }]);
        if (node) nodes.push(node);
        rest = rest.slice(end + 2);
        continue;
      }
    }

    // Strikethrough ~~...~~
    if (rest.startsWith('~~')) {
      const end = rest.indexOf('~~', 2);
      if (end > 2) {
        const strikeText = rest.slice(2, end);
        const node = makeTextNode(strikeText, [{ type: 'strike' }]);
        if (node) nodes.push(node);
        rest = rest.slice(end + 2);
        continue;
      }
    }

    // Italic *...* (avoid matching ** or space-padded *)
    if (rest.startsWith('*') && !rest.startsWith('**') && rest.length > 2 && rest[1] !== ' ') {
      const end = rest.indexOf('*', 1);
      if (end > 1 && rest[end - 1] !== ' ') {
        const italicText = rest.slice(1, end);
        const node = makeTextNode(italicText, [{ type: 'italic' }]);
        if (node) nodes.push(node);
        rest = rest.slice(end + 1);
        continue;
      }
    }

    // Link [label](href)
    if (rest.startsWith('[')) {
      const closeBracket = rest.indexOf(']', 1);
      if (closeBracket > 1 && rest[closeBracket + 1] === '(') {
        const label = rest.slice(1, closeBracket);
        if (!label.includes('\n')) {
          let depth = 1;
          let end = -1;
          for (let idx = closeBracket + 2; idx < rest.length; idx++) {
            const ch = rest[idx];
            if (ch === '(') depth++;
            else if (ch === ')') {
              depth--;
              if (depth === 0) {
                end = idx;
                break;
              }
            } else if (ch === '\n') {
              break;
            }
          }
          if (end > closeBracket + 2) {
            const href = rest.slice(closeBracket + 2, end).trim();
            if (label && href && isSafeHref(href)) {
              const node = makeTextNode(label, [{ type: 'link', attrs: { href } }]);
              if (node) nodes.push(node);
              rest = rest.slice(end + 1);
              continue;
            }
          }
        }
      }
    }

    // Consume until next potential markdown token
    let next = rest.length;
    for (const tok of ['`', '**', '__', '~~', '*', '[']) {
      const idx = rest.indexOf(tok, 1);
      if (idx > 0 && idx < next) {
        next = idx;
      }
    }
    pushPlain(rest.slice(0, next));
    rest = rest.slice(next);
  }

  return nodes;
}

const TASK_ITEM_RE = /^[-*]\s+\[([ xX])\]\s*(.*)$/;
const BULLET_ITEM_RE = /^[-*]\s+(.*)$/;
const ORDERED_ITEM_RE = /^(\d{1,3})\.\s+(.*)$/;
const HEADING_RE = /^(#{1,6})\s+(.*)$/;

export function markdownToTipTapNodes(md: string): TipTapJSON[] {
  const cleaned = md.replace(/^\ufeff/, '').replace(/\r\n?/g, '\n');
  const lines = cleaned.split('\n');
  const blocks: TipTapJSON[] = [];

  let i = 0;
  while (i < lines.length) {
    const trimmed = lines[i].trim();
    if (!trimmed) {
      i++;
      continue;
    }

    // Fenced code block
    if (trimmed.startsWith('```')) {
      const language = trimmed.slice(3).trim();
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      const codeStr = codeLines.join('\n');
      blocks.push({
        type: 'codeBlock',
        attrs: { language },
        ...(codeStr ? { content: [{ type: 'text', text: codeStr }] } : {}),
      });
      continue;
    }

    // Math block $$ ... $$ (single-line or multi-line)
    if (trimmed.startsWith('$$') && trimmed.endsWith('$$') && trimmed.length > 4) {
      blocks.push({
        type: 'mathBlock',
        attrs: { latex: trimmed.slice(2, -2).trim() },
      });
      i++;
      continue;
    }
    if (trimmed === '$$') {
      const mathLines: string[] = [];
      i++;
      while (i < lines.length && lines[i].trim() !== '$$') {
        mathLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push({
        type: 'mathBlock',
        attrs: { latex: mathLines.join('\n') },
      });
      continue;
    }

    // Horizontal rule
    if (trimmed === '---' || trimmed === '***' || trimmed === '___') {
      blocks.push({ type: 'horizontalRule' });
      i++;
      continue;
    }

    // Headings
    const headingMatch = HEADING_RE.exec(trimmed);
    if (headingMatch) {
      const level = Math.min(headingMatch[1].length, 3);
      const inline = parseInlineMarkdownToTipTap(headingMatch[2].trim());
      blocks.push({
        type: 'heading',
        attrs: { level },
        ...(inline.length > 0 ? { content: inline } : {}),
      });
      i++;
      continue;
    }

    // Task list
    if (TASK_ITEM_RE.test(trimmed)) {
      const items: TipTapJSON[] = [];
      while (i < lines.length) {
        const m = TASK_ITEM_RE.exec(lines[i].trim());
        if (!m) break;
        const checked = m[1].toLowerCase() === 'x';
        items.push({
          type: 'taskItem',
          attrs: { checked },
          content: [makeParagraph(m[2])],
        });
        i++;
      }
      if (items.length > 0) {
        blocks.push({ type: 'taskList', content: items });
      }
      continue;
    }

    // Bullet list
    if (BULLET_ITEM_RE.test(trimmed) && !TASK_ITEM_RE.test(trimmed)) {
      const items: TipTapJSON[] = [];
      while (i < lines.length) {
        const t = lines[i].trim();
        if (TASK_ITEM_RE.test(t)) break;
        const m = BULLET_ITEM_RE.exec(t);
        if (!m) break;
        items.push({
          type: 'listItem',
          content: [makeParagraph(m[1])],
        });
        i++;
      }
      if (items.length > 0) {
        blocks.push({ type: 'bulletList', content: items });
      }
      continue;
    }

    // Ordered list
    if (ORDERED_ITEM_RE.test(trimmed)) {
      const items: TipTapJSON[] = [];
      while (i < lines.length) {
        const m = ORDERED_ITEM_RE.exec(lines[i].trim());
        if (!m) break;
        items.push({
          type: 'listItem',
          content: [makeParagraph(m[2])],
        });
        i++;
      }
      if (items.length > 0) {
        blocks.push({ type: 'orderedList', content: items });
      }
      continue;
    }

    // Blockquote
    if (trimmed.startsWith('>')) {
      const quoteLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith('>')) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, '').trim());
        i++;
      }
      const qParagraphs = quoteLines.filter(Boolean).map((line) => makeParagraph(line));
      blocks.push({
        type: 'blockquote',
        content: qParagraphs.length > 0 ? qParagraphs : [{ type: 'paragraph' }],
      });
      continue;
    }

    // Standalone image ![alt](src)
    const imgMatch = /^!\[([^\]]*)\]\(([^)]+)\)$/.exec(trimmed);
    if (imgMatch && isSafeHref(imgMatch[2])) {
      blocks.push({
        type: 'image',
        attrs: { src: imgMatch[2].trim(), alt: imgMatch[1] },
      });
      i++;
      continue;
    }

    // Pipe table
    if (
      trimmed.startsWith('|') &&
      trimmed.endsWith('|') &&
      i + 1 < lines.length &&
      isTableSeparatorRow(lines[i + 1])
    ) {
      const headerCells = splitPipeRow(trimmed);
      const colCount = Math.max(headerCells.length, 1);
      const rows: TipTapJSON[] = [
        {
          type: 'tableRow',
          content: Array.from({ length: colCount }, (_, idx) => ({
            type: 'tableHeader',
            content: [makeParagraph(headerCells[idx] ?? '')],
          })),
        },
      ];
      i += 2;
      while (i < lines.length && lines[i].trim().startsWith('|')) {
        const cells = splitPipeRow(lines[i]);
        rows.push({
          type: 'tableRow',
          content: Array.from({ length: colCount }, (_, idx) => ({
            type: 'tableCell',
            content: [makeParagraph(cells[idx] ?? '')],
          })),
        });
        i++;
      }
      blocks.push({ type: 'table', content: rows });
      continue;
    }

    // Default paragraph
    blocks.push(makeParagraph(trimmed));
    i++;
  }

  return blocks.length > 0 ? blocks : [{ type: 'paragraph' }];
}

export function markdownToInsertContent(md: string, preferInline: boolean): TipTapJSON[] {
  const blocks = markdownToTipTapNodes(md);
  if (
    preferInline &&
    blocks.length === 1 &&
    blocks[0].type === 'paragraph' &&
    Array.isArray(blocks[0].content) &&
    blocks[0].content.length > 0
  ) {
    return blocks[0].content;
  }
  return blocks;
}
