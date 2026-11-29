import { useEffect, useState } from 'react';
import { Node, mergeAttributes } from '@tiptap/core';
import { NodeViewContent, NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react';
import { ChevronRight } from 'lucide-react';
import { useI18n } from '@/lib/i18n';

function ToggleView({ node, updateAttributes, editor }: NodeViewProps) {
  const { t } = useI18n();
  const attrOpen = node.attrs.open !== false;
  const [localOpen, setLocalOpen] = useState(attrOpen);
  const summary = (node.attrs.summary as string) || '';

  useEffect(() => {
    setLocalOpen(attrOpen);
  }, [attrOpen]);

  const open = editor.isEditable ? attrOpen : localOpen;

  const handleToggle = () => {
    if (editor.isEditable) {
      updateAttributes({ open: !open });
    } else {
      setLocalOpen((v) => !v);
    }
  };

  return (
    <NodeViewWrapper className="my-2 rounded-lg border border-slate-200/80 dark:border-zinc-700/70 bg-slate-50/40 dark:bg-zinc-800/30 px-3 py-2">
      <div className="flex items-center gap-1.5" contentEditable={false}>
        <button
          type="button"
          aria-expanded={open}
          aria-label={open ? t('node.toggle.collapse') : t('node.toggle.expand')}
          onClick={handleToggle}
          className="p-0.5 rounded hover:bg-slate-200/70 dark:hover:bg-zinc-700 transition text-slate-500"
        >
          <ChevronRight className={`w-4 h-4 transition-transform ${open ? 'rotate-90' : ''}`} />
        </button>
        <input
          type="text"
          value={summary}
          readOnly={!editor.isEditable}
          placeholder={t('node.toggle.placeholder')}
          onChange={(e) => updateAttributes({ summary: e.target.value })}
          className="flex-1 bg-transparent text-sm font-medium outline-none placeholder:text-slate-400"
        />
      </div>
      {open && (
        <div className="pl-6 pt-1.5">
          <NodeViewContent />
        </div>
      )}
    </NodeViewWrapper>
  );
}

export const ToggleExtension = Node.create({
  name: 'toggle',
  group: 'block',
  content: 'block+',
  defining: true,
  addAttributes() {
    return {
      summary: { default: '点击展开详情' },
      open: { default: true },
    };
  },
  parseHTML() {
    return [{ tag: 'div[data-type="toggle"]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-type': 'toggle' }), 0];
  },
  addNodeView() {
    return ReactNodeViewRenderer(ToggleView);
  },
});
