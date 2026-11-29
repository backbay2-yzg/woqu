import { useEffect, useRef, useState } from 'react';
import { Node, mergeAttributes } from '@tiptap/core';
import { NodeViewContent, NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react';
import { useI18n } from '@/lib/i18n';

export const CALLOUT_COLORS: Record<string, { bg: string; border: string; label: string }> = {
  blue: { bg: 'bg-blue-50/90 dark:bg-blue-950/35', border: 'border-blue-200 dark:border-blue-800/60', label: '蓝' },
  gray: { bg: 'bg-slate-100/90 dark:bg-zinc-800/60', border: 'border-slate-200 dark:border-zinc-700', label: '灰' },
  green: { bg: 'bg-emerald-50/90 dark:bg-emerald-950/35', border: 'border-emerald-200 dark:border-emerald-800/60', label: '绿' },
  yellow: { bg: 'bg-amber-50/90 dark:bg-amber-950/35', border: 'border-amber-200 dark:border-amber-800/60', label: '黄' },
  orange: { bg: 'bg-orange-50/90 dark:bg-orange-950/35', border: 'border-orange-200 dark:border-orange-800/60', label: '橙' },
  red: { bg: 'bg-rose-50/90 dark:bg-rose-950/35', border: 'border-rose-200 dark:border-rose-800/60', label: '红' },
  purple: { bg: 'bg-purple-50/90 dark:bg-purple-950/35', border: 'border-purple-200 dark:border-purple-800/60', label: '紫' },
  pink: { bg: 'bg-pink-50/90 dark:bg-pink-950/35', border: 'border-pink-200 dark:border-pink-800/60', label: '粉' },
};

const CALLOUT_ICONS = ['💡', '📌', '⚠️', '✅', '🔥', '🚀', '💬', '✨'];

function CalloutView({ node, updateAttributes, editor }: NodeViewProps) {
  const { t } = useI18n();
  const color = (node.attrs.color as string) || 'blue';
  const icon = (node.attrs.icon as string) || '💡';
  const style = CALLOUT_COLORS[color] || CALLOUT_COLORS.blue;
  const [showPicker, setShowPicker] = useState(false);
  const pickerRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!showPicker) return;
    const onDown = (e: MouseEvent) => {
      if (pickerRef.current && e.target instanceof globalThis.Node && !pickerRef.current.contains(e.target)) {
        setShowPicker(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setShowPicker(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [showPicker]);

  return (
    <NodeViewWrapper
      className={`my-2 rounded-lg border px-4 py-3 flex items-start gap-3 relative ${style.bg} ${style.border}`}
    >
      <div ref={pickerRef} className="relative select-none" contentEditable={false}>
        <button
          type="button"
          onClick={() => editor.isEditable && setShowPicker((v) => !v)}
          className="text-xl leading-none p-1 rounded hover:bg-black/5 dark:hover:bg-white/10 transition"
          title={t('node.callout.pickerTitle')}
        >
          {icon}
        </button>
        {showPicker && editor.isEditable && (
          <div className="absolute left-0 top-9 z-30 w-56 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-xl p-2.5 space-y-2">
            <div className="flex flex-wrap gap-1">
              {CALLOUT_ICONS.map((ic) => (
                <button
                  key={ic}
                  type="button"
                  onClick={() => {
                    updateAttributes({ icon: ic });
                    setShowPicker(false);
                  }}
                  className="p-1.5 rounded hover:bg-slate-100 dark:hover:bg-zinc-800 text-base"
                >
                  {ic}
                </button>
              ))}
            </div>
            <div className="flex flex-wrap gap-1.5 pt-1 border-t border-slate-100 dark:border-zinc-800">
              {Object.entries(CALLOUT_COLORS).map(([key, c]) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => {
                    updateAttributes({ color: key });
                    setShowPicker(false);
                  }}
                  className={`w-6 h-6 rounded-full border ${c.bg} ${c.border} ${
                    color === key ? 'ring-2 ring-blue-500' : ''
                  }`}
                  title={c.label}
                />
              ))}
            </div>
          </div>
        )}
      </div>
      <div className="flex-1 min-w-0">
        <NodeViewContent />
      </div>
    </NodeViewWrapper>
  );
}

export const CalloutExtension = Node.create({
  name: 'callout',
  group: 'block',
  content: 'block+',
  defining: true,
  addAttributes() {
    return {
      icon: { default: '💡' },
      color: { default: 'blue' },
    };
  },
  parseHTML() {
    return [{ tag: 'div[data-type="callout"]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-type': 'callout' }), 0];
  },
  addNodeView() {
    return ReactNodeViewRenderer(CalloutView);
  },
});
