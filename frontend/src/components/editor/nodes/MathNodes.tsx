import { useEffect, useState } from 'react';
import { Node, mergeAttributes } from '@tiptap/core';
import { NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react';
import { Sigma } from 'lucide-react';
import { useI18n } from '@/lib/i18n';
import { getLoadedKatex, loadKatex } from '@/lib/katexLoader';

function useKatexHtml(latex: string, displayMode: boolean): { html: string; errMsg: string; loading: boolean } {
  const { t } = useI18n();
  const [katexMod, setKatexMod] = useState(() => getLoadedKatex());

  useEffect(() => {
    if (katexMod) return;
    let active = true;
    void loadKatex().then((mod) => {
      if (active) setKatexMod(mod);
    });
    return () => {
      active = false;
    };
  }, [katexMod]);

  if (!katexMod) {
    return { html: '', errMsg: '', loading: true };
  }
  try {
    const html = katexMod.renderToString(latex, {
      displayMode,
      throwOnError: false,
      trust: false,
    });
    return { html, errMsg: '', loading: false };
  } catch (e) {
    return { html: '', errMsg: e instanceof Error ? e.message : t('node.math.latexError'), loading: false };
  }
}

function MathBlockView({ node, updateAttributes, editor }: NodeViewProps) {
  const { t } = useI18n();
  const latex = (node.attrs.latex as string) || '';
  const [editing, setEditing] = useState(false);
  const { html, errMsg, loading } = useKatexHtml(latex || 'E = mc^2', true);

  return (
    <NodeViewWrapper className="my-3 rounded-lg border border-slate-200 dark:border-zinc-700 bg-slate-50/70 dark:bg-zinc-800/40 p-3">
      {editing && editor.isEditable ? (
        <div className="space-y-2" contentEditable={false}>
          <textarea
            value={latex}
            onChange={(e) => updateAttributes({ latex: e.target.value })}
            rows={3}
            placeholder={t('node.math.placeholder')}
            className="w-full rounded border border-slate-300 dark:border-zinc-600 bg-white dark:bg-zinc-900 p-2 font-mono text-sm outline-none"
          />
          <div className="flex justify-end">
            <button
              type="button"
              onClick={() => setEditing(false)}
              className="px-3 py-1 rounded bg-blue-600 text-white text-xs hover:bg-blue-700"
            >
              {t('common.done')}
            </button>
          </div>
        </div>
      ) : (
        <div
          onClick={() => editor.isEditable && setEditing(true)}
          className="cursor-pointer text-center py-1 overflow-x-auto"
          contentEditable={false}
          title={editor.isEditable ? t('node.math.editBlockTitle') : undefined}
        >
          {errMsg ? (
            <span className="text-rose-500 text-xs">{errMsg}</span>
          ) : loading ? (
            <span className="text-xs text-slate-400 font-mono">{latex || 'E = mc^2'}</span>
          ) : (
            <div dangerouslySetInnerHTML={{ __html: html }} />
          )}
        </div>
      )}
    </NodeViewWrapper>
  );
}

export const MathBlockExtension = Node.create({
  name: 'mathBlock',
  group: 'block',
  atom: true,
  addAttributes() {
    return { latex: { default: 'E = mc^2' } };
  },
  parseHTML() {
    return [{ tag: 'div[data-type="mathBlock"]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-type': 'mathBlock' })];
  },
  addNodeView() {
    return ReactNodeViewRenderer(MathBlockView);
  },
});

function MathInlineView({ node, updateAttributes, editor }: NodeViewProps) {
  const { t } = useI18n();
  const latex = (node.attrs.latex as string) || 'x^2';
  const [editing, setEditing] = useState(false);
  const { html, errMsg, loading } = useKatexHtml(latex, false);

  return (
    <NodeViewWrapper as="span" className="inline-flex items-center mx-0.5 align-baseline" contentEditable={false}>
      {editing && editor.isEditable ? (
        <input
          autoFocus
          value={latex}
          onChange={(e) => updateAttributes({ latex: e.target.value })}
          onBlur={() => setEditing(false)}
          onKeyDown={(e) => {
            if ((e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229) || e.key === 'Escape') {
              setEditing(false);
            }
          }}
          className="px-1.5 py-0.5 text-xs font-mono border border-blue-400 rounded bg-white dark:bg-zinc-900 outline-none"
        />
      ) : errMsg ? (
        <span
          onClick={() => editor.isEditable && setEditing(true)}
          className="px-1 py-0.5 rounded bg-rose-50 dark:bg-rose-950/40 text-rose-500 text-xs cursor-pointer"
        >
          {errMsg}
        </span>
      ) : loading ? (
        <span
          onClick={() => editor.isEditable && setEditing(true)}
          className="px-1 py-0.5 rounded bg-slate-100 dark:bg-zinc-800 text-xs font-mono cursor-pointer"
        >
          {latex}
        </span>
      ) : (
        <span
          onClick={() => editor.isEditable && setEditing(true)}
          title={editor.isEditable ? t('node.math.editInlineTitle') : undefined}
          className="px-1 py-0.5 rounded bg-slate-100 dark:bg-zinc-800 cursor-pointer"
          dangerouslySetInnerHTML={{ __html: html }}
        />
      )}
    </NodeViewWrapper>
  );
}

export const MathInlineExtension = Node.create({
  name: 'mathInline',
  group: 'inline',
  inline: true,
  atom: true,
  addAttributes() {
    return { latex: { default: 'a^2 + b^2 = c^2' } };
  },
  parseHTML() {
    return [{ tag: 'span[data-type="mathInline"]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return ['span', mergeAttributes(HTMLAttributes, { 'data-type': 'mathInline' })];
  },
  addNodeView() {
    return ReactNodeViewRenderer(MathInlineView);
  },
});

export { Sigma };
