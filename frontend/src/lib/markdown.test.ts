import { describe, expect, it } from 'vitest';
import type { TipTapJSON } from '@/types';
import {
  isSafeHref,
  isSafeImageSrc,
  markdownToInsertContent,
  markdownToTipTapNodes,
  parseInlineMarkdownToTipTap,
} from './markdown';

function collectTextNodes(nodes: TipTapJSON[]): TipTapJSON[] {
  const out: TipTapJSON[] = [];
  for (const node of nodes) {
    if (node.type === 'text') out.push(node);
    if (Array.isArray(node.content)) {
      out.push(...collectTextNodes(node.content));
    }
  }
  return out;
}

describe('markdown to TipTap converter', () => {
  it('parses headings, inline marks, lists, task items, blockquotes, code blocks, and tables', () => {
    const sample = `\ufeff## 核心摘要
「我趣文档」支持 **粗体**、*斜体*、~~删除线~~、\`Ctrl+K\` 与 [官网](https://example.com)。

- **斜杠命令**：输入 \`/\` 插入块
- 列表项二

1. 第一步
2. 第二步

- [ ] 待办任务一
- [x] 已完成任务二

> 引用提示：注意备份

\`\`\`ts
const x = 1;
\`\`\`

| 列A | 列B |
| --- | --- |
| 值1 | 值2 |
`;

    const nodes = markdownToTipTapNodes(sample);
    const types = nodes.map((n) => n.type);
    expect(types).toContain('heading');
    expect(types).toContain('paragraph');
    expect(types).toContain('bulletList');
    expect(types).toContain('orderedList');
    expect(types).toContain('taskList');
    expect(types).toContain('blockquote');
    expect(types).toContain('codeBlock');
    expect(types).toContain('table');

    const heading = nodes.find((n) => n.type === 'heading');
    expect(heading?.attrs?.level).toBe(2);

    const taskList = nodes.find((n) => n.type === 'taskList');
    expect(taskList?.content?.[0]?.attrs?.checked).toBe(false);
    expect(taskList?.content?.[1]?.attrs?.checked).toBe(true);

    // Ensure zero empty text nodes anywhere in AST
    const texts = collectTextNodes(nodes);
    expect(texts.length).toBeGreaterThan(0);
    for (const t of texts) {
      expect(typeof t.text).toBe('string');
      expect((t.text || '').length).toBeGreaterThan(0);
    }
  });

  it('never emits empty text nodes for empty marks or empty input', () => {
    expect(parseInlineMarkdownToTipTap('')).toEqual([]);
    expect(parseInlineMarkdownToTipTap('`` **** ~~~~')).not.toContainEqual({
      type: 'text',
      text: '',
    });
    expect(markdownToTipTapNodes('   \n\n  ')).toEqual([{ type: 'paragraph' }]);
  });

  it('returns inline nodes for single-paragraph replacement when preferInline=true', () => {
    const inline = markdownToInsertContent('欢迎使用 **我趣文档**，让创作更高效。', true);
    expect(inline.every((n) => n.type === 'text')).toBe(true);
    expect(inline.some((n) => n.marks?.some((m) => m.type === 'bold'))).toBe(true);

    const blocks = markdownToInsertContent('## 标题\n\n第一段', true);
    expect(blocks[0].type).toBe('heading');
    expect(blocks[1].type).toBe('paragraph');
  });

  it('rejects unsafe URLs (javascript:, data:, protocol-relative, control chars) and keeps safe URLs', () => {
    expect(isSafeHref('https://example.com/path')).toBe(true);
    expect(isSafeHref('http://127.0.0.1:8080/uploads/a.png')).toBe(true);
    expect(isSafeHref('/uploads/test.png')).toBe(true);
    expect(isSafeHref('#section-1')).toBe(true);
    expect(isSafeHref('mailto:user@example.com')).toBe(true);

    expect(isSafeHref('javascript:alert(1)')).toBe(false);
    expect(isSafeHref('  JaVaScRiPt:alert(1)')).toBe(false);
    expect(isSafeHref('java\tscript:alert(1)')).toBe(false);
    expect(isSafeHref('java\nscript:alert(1)')).toBe(false);
    expect(isSafeHref('\u0001javascript:alert(1)')).toBe(false);
    expect(isSafeHref('vbscript:msgbox(1)')).toBe(false);
    expect(isSafeHref('data:text/html,<script>alert(1)</script>')).toBe(false);
    expect(isSafeHref('//evil.example/phish')).toBe(false);
    expect(isSafeHref('https://example.com/\nfoo')).toBe(false);
    expect(isSafeHref('')).toBe(false);
    expect(isSafeHref('./local/page')).toBe(true);
    expect(isSafeHref('../parent/page')).toBe(true);

    // isSafeImageSrc allows safe URLs and raster data URIs, rejects SVG/HTML/JS
    expect(isSafeImageSrc('https://example.com/pic.png')).toBe(true);
    expect(isSafeImageSrc('/uploads/pic.webp')).toBe(true);
    expect(isSafeImageSrc('data:image/png;base64,iVBORw0KGgo=')).toBe(true);
    expect(isSafeImageSrc('data:image/jpeg;base64,/9j/4AAQ')).toBe(true);
    expect(isSafeImageSrc('data:image/svg+xml;base64,PHN2Zy8+')).toBe(false);
    expect(isSafeImageSrc('data:image/svg+xml,<svg onload=alert(1)>')).toBe(false);
    expect(isSafeImageSrc('java\tscript:alert(1)')).toBe(false);
    expect(isSafeImageSrc('javascript:alert(1)')).toBe(false);

    const xssInline = parseInlineMarkdownToTipTap('[click](javascript:alert(1))');
    expect(xssInline.every((n) => !n.marks?.some((m) => m.type === 'link'))).toBe(true);

    const xssImg = markdownToTipTapNodes('![img](javascript:alert(1))');
    expect(xssImg[0].type).toBe('paragraph');
  });

  it('preserves [1] citations before markdown links and supports parenthesized URLs & math blocks', () => {
    const inline = parseInlineMarkdownToTipTap('参考资料 [1] 详情见 [维基](https://en.wikipedia.org/wiki/Tree_(data_structure))。');
    expect(inline[0].text).toBe('参考资料 [1] 详情见 ');
    expect(inline[0].marks).toBeUndefined();
    expect(inline[1].text).toBe('维基');
    expect(inline[1].marks).toEqual([
      { type: 'link', attrs: { href: 'https://en.wikipedia.org/wiki/Tree_(data_structure)' } },
    ]);

    const mathNodes = markdownToTipTapNodes('$$ E = mc^2 $$\n\n$$\n\\sum_{i=1}^n x_i\n$$');
    expect(mathNodes).toEqual([
      { type: 'mathBlock', attrs: { latex: 'E = mc^2' } },
      { type: 'mathBlock', attrs: { latex: '\\sum_{i=1}^n x_i' } },
    ]);
  });
});
