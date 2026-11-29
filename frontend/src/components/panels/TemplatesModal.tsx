import React, { useEffect, useState } from 'react';
import { BookTemplate, Plus, Trash2, X } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import type { TemplateItem, TipTapJSON } from '@/types';

interface TemplatesModalProps {
  open: boolean;
  onClose: () => void;
  onNavigatePage: (pageId: string) => void;
}

function extractInlineText(node?: TipTapJSON): string {
  if (!node) return '';
  if (node.text) return node.text;
  if (node.type === 'hardBreak') return ' ';
  if (node.type === 'pageMention') return `[[${String(node.attrs?.label || '')}]]`;
  if (node.type === 'mathInline') return `$${String(node.attrs?.latex || '')}$`;
  if (!Array.isArray(node.content)) return '';
  return node.content.map(extractInlineText).join('');
}

interface PreviewBlock {
  kind: 'h1' | 'h2' | 'h3' | 'p' | 'bullet' | 'ordered' | 'task' | 'quote' | 'callout' | 'code' | 'hr' | 'table';
  text: string;
  checked?: boolean;
  icon?: string;
}

function extractPreviewBlocks(doc?: TipTapJSON | null): PreviewBlock[] {
  if (!doc || !Array.isArray(doc.content)) return [];
  const out: PreviewBlock[] = [];
  const push = (b: PreviewBlock) => {
    if (out.length < 28) out.push(b);
  };

  const walk = (nodes: TipTapJSON[]) => {
    for (const n of nodes) {
      if (out.length >= 28) break;
      switch (n.type) {
        case 'heading': {
          const lvl = Number(n.attrs?.level) || 2;
          const text = extractInlineText(n).trim();
          if (text) push({ kind: lvl <= 1 ? 'h1' : lvl === 2 ? 'h2' : 'h3', text });
          break;
        }
        case 'paragraph': {
          const text = extractInlineText(n).trim();
          if (text) push({ kind: 'p', text });
          break;
        }
        case 'bulletList': {
          for (const item of n.content || []) {
            const text = extractInlineText(item).trim();
            if (text) push({ kind: 'bullet', text });
          }
          break;
        }
        case 'orderedList': {
          (n.content || []).forEach((item, idx) => {
            const text = extractInlineText(item).trim();
            if (text) push({ kind: 'ordered', text: `${idx + 1}. ${text}` });
          });
          break;
        }
        case 'taskList': {
          for (const item of n.content || []) {
            const text = extractInlineText(item).trim();
            if (text) push({ kind: 'task', text, checked: Boolean(item.attrs?.checked) });
          }
          break;
        }
        case 'blockquote': {
          const text = extractInlineText(n).trim();
          if (text) push({ kind: 'quote', text });
          break;
        }
        case 'callout': {
          const text = extractInlineText(n).trim();
          if (text) push({ kind: 'callout', text, icon: String(n.attrs?.icon || '💡') });
          break;
        }
        case 'codeBlock': {
          const text = extractInlineText(n).trim();
          if (text) push({ kind: 'code', text: text.slice(0, 160) });
          break;
        }
        case 'horizontalRule': {
          push({ kind: 'hr', text: '' });
          break;
        }
        case 'table': {
          const rowCount = n.content?.length || 0;
          const colCount = n.content?.[0]?.content?.length || 0;
          push({ kind: 'table', text: `Table (${rowCount} × ${colCount})` });
          break;
        }
        default: {
          if (Array.isArray(n.content)) {
            walk(n.content);
          }
        }
      }
    }
  };

  walk(doc.content);
  return out;
}

export const TemplatesModal: React.FC<TemplatesModalProps> = ({ open, onClose, onNavigatePage }) => {
  const { t } = useI18n();
  const activePage = useAppStore((s) => s.activePage);
  const loadTree = useAppStore((s) => s.loadTree);

  const [templates, setTemplates] = useState<TemplateItem[]>([]);
  const [selected, setSelected] = useState<TemplateItem | null>(null);
  const [saveName, setSaveName] = useState('');
  const [saving, setSaving] = useState(false);
  const [instantiating, setInstantiating] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = async (preferredId?: string) => {
    try {
      const list = await api.listTemplates();
      setTemplates(list);
      setSelected((prev) => {
        const targetId = preferredId ?? prev?.id;
        return (targetId && list.find((item) => item.id === targetId)) || list[0] || null;
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : t('templates.errLoad'));
    }
  };

  useEffect(() => {
    if (open) {
      setError(null);
      void load();
      setSaveName(activePage ? t('templates.defaultSaveSuffix', { title: activePage.title }) : '');
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  const previewBlocks = selected ? extractPreviewBlocks(selected.content_json) : [];

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('templates.title')}
      onClick={onClose}
      className="fixed inset-0 z-50 bg-black/45 backdrop-blur-xs flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-3xl rounded-2xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl overflow-hidden flex flex-col max-h-[84vh]"
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-zinc-800">
          <div className="flex items-center gap-2 text-sm font-semibold">
            <BookTemplate className="w-4 h-4 text-blue-600" />
            <span>{t('templates.title')}</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className="p-1 rounded hover:bg-slate-100 dark:hover:bg-zinc-800"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 min-h-0 grid grid-cols-1 md:grid-cols-12">
          <div className="md:col-span-5 border-b md:border-b-0 md:border-r border-slate-200 dark:border-zinc-800 p-3 overflow-y-auto space-y-1.5 max-h-48 md:max-h-none">
            {templates.map((tpl) => (
              <div
                key={tpl.id}
                onClick={() => setSelected(tpl)}
                className={`flex items-center justify-between p-2.5 rounded-xl cursor-pointer border transition ${
                  selected?.id === tpl.id
                    ? 'border-blue-400 bg-blue-50/70 dark:bg-blue-950/30'
                    : 'border-transparent hover:bg-slate-100 dark:hover:bg-zinc-800'
                }`}
              >
                <div className="min-w-0">
                  <div className="text-xs font-semibold flex items-center gap-1.5">
                    <span>{tpl.icon}</span>
                    <span className="truncate">{tpl.name}</span>
                  </div>
                  <div className="text-[11px] text-slate-400 mt-0.5">{tpl.category}</div>
                </div>
                {!tpl.is_builtin && (
                  <button
                    type="button"
                    onClick={async (e) => {
                      e.stopPropagation();
                      setError(null);
                      try {
                        await api.deleteTemplate(tpl.id);
                        await load();
                      } catch (err) {
                        setError(err instanceof Error ? err.message : t('templates.errDelete'));
                      }
                    }}
                    className="p-1 text-slate-400 hover:text-rose-500"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                )}
              </div>
            ))}
          </div>

          <div className="md:col-span-7 p-5 flex flex-col justify-between gap-4 min-h-0 overflow-y-auto">
            {error && (
              <div className="rounded-lg bg-rose-50 dark:bg-rose-950/40 text-rose-600 dark:text-rose-300 px-3 py-2 text-xs">
                {error}
              </div>
            )}
            {selected ? (
              <div className="space-y-3 min-h-0 flex flex-col flex-1">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 text-lg font-bold min-w-0">
                    <span>{selected.icon}</span>
                    <span className="truncate">{selected.name}</span>
                  </div>
                  <button
                    type="button"
                    disabled={instantiating}
                    onClick={async () => {
                      setError(null);
                      setInstantiating(true);
                      try {
                        const created = await api.instantiateTemplate(selected.id, null);
                        await loadTree();
                        onNavigatePage(created.id);
                        onClose();
                      } catch (err) {
                        setError(err instanceof Error ? err.message : t('templates.errInstantiate'));
                      } finally {
                        setInstantiating(false);
                      }
                    }}
                    className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-60 text-white text-xs font-medium shrink-0"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    {instantiating ? t('templates.creating') : t('templates.useTemplate')}
                  </button>
                </div>

                <div className="text-xs text-slate-500 dark:text-zinc-400 leading-relaxed">
                  {selected.description || t('templates.defaultDesc')}
                </div>

                {/* Readable Content Preview */}
                <div className="rounded-xl border border-slate-200 dark:border-zinc-800 bg-slate-50/70 dark:bg-zinc-950/40 p-3.5 flex-1 min-h-[140px] max-h-64 overflow-y-auto space-y-1.5">
                  <div className="text-[10px] font-semibold uppercase tracking-wide text-slate-400 pb-1 border-b border-slate-200/70 dark:border-zinc-800">
                    {t('templates.previewLabel')}
                  </div>
                  {previewBlocks.length === 0 ? (
                    <div className="text-xs text-slate-400 py-4 text-center">
                      {t('templates.previewEmpty')}
                    </div>
                  ) : (
                    previewBlocks.map((b, idx) => {
                      if (b.kind === 'h1') {
                        return (
                          <div key={idx} className="text-sm font-bold text-slate-800 dark:text-zinc-100 pt-1">
                            {b.text}
                          </div>
                        );
                      }
                      if (b.kind === 'h2') {
                        return (
                          <div key={idx} className="text-xs font-bold text-slate-700 dark:text-zinc-200 pt-1">
                            {b.text}
                          </div>
                        );
                      }
                      if (b.kind === 'h3') {
                        return (
                          <div key={idx} className="text-xs font-semibold text-slate-600 dark:text-zinc-300 pt-0.5">
                            {b.text}
                          </div>
                        );
                      }
                      if (b.kind === 'bullet') {
                        return (
                          <div key={idx} className="text-xs text-slate-600 dark:text-zinc-300 pl-3 relative">
                            <span className="absolute left-0 text-slate-400">•</span>
                            {b.text}
                          </div>
                        );
                      }
                      if (b.kind === 'ordered') {
                        return (
                          <div key={idx} className="text-xs text-slate-600 dark:text-zinc-300 pl-2">
                            {b.text}
                          </div>
                        );
                      }
                      if (b.kind === 'task') {
                        return (
                          <div key={idx} className="text-xs text-slate-600 dark:text-zinc-300 flex items-center gap-1.5">
                            <span className="text-slate-400">{b.checked ? '☑' : '☐'}</span>
                            <span className={b.checked ? 'line-through opacity-60' : ''}>{b.text}</span>
                          </div>
                        );
                      }
                      if (b.kind === 'callout') {
                        return (
                          <div
                            key={idx}
                            className="text-xs rounded-lg bg-blue-50/70 dark:bg-blue-950/30 border border-blue-200/70 dark:border-blue-800/50 px-2.5 py-1.5 flex items-start gap-1.5 text-slate-700 dark:text-zinc-200"
                          >
                            <span>{b.icon || '💡'}</span>
                            <span>{b.text}</span>
                          </div>
                        );
                      }
                      if (b.kind === 'quote') {
                        return (
                          <div
                            key={idx}
                            className="text-xs border-l-2 border-slate-300 dark:border-zinc-600 pl-2.5 text-slate-500 dark:text-zinc-400 italic"
                          >
                            {b.text}
                          </div>
                        );
                      }
                      if (b.kind === 'code') {
                        return (
                          <pre
                            key={idx}
                            className="text-[11px] font-mono rounded-md bg-slate-200/70 dark:bg-zinc-800 px-2 py-1 text-slate-700 dark:text-zinc-300 truncate"
                          >
                            {b.text}
                          </pre>
                        );
                      }
                      if (b.kind === 'table') {
                        return (
                          <div
                            key={idx}
                            className="text-[11px] rounded-md border border-dashed border-slate-300 dark:border-zinc-700 px-2 py-1 text-slate-500"
                          >
                            {b.text}
                          </div>
                        );
                      }
                      if (b.kind === 'hr') {
                        return <hr key={idx} className="border-slate-200 dark:border-zinc-700 my-1" />;
                      }
                      return (
                        <div key={idx} className="text-xs text-slate-600 dark:text-zinc-300 leading-relaxed">
                          {b.text}
                        </div>
                      );
                    })
                  )}
                </div>
              </div>
            ) : (
              <div className="text-xs text-slate-400">{t('templates.selectHint')}</div>
            )}

            {activePage && !activePage.is_database && (
              <div className="rounded-xl border border-slate-200 dark:border-zinc-800 bg-slate-50/70 dark:bg-zinc-800/40 p-3.5 space-y-2 shrink-0">
                <div className="text-xs font-semibold">{t('templates.saveCurrentTitle')}</div>
                <div className="flex gap-2">
                  <input
                    value={saveName}
                    onChange={(e) => setSaveName(e.target.value)}
                    placeholder={t('templates.namePlaceholder')}
                    className="flex-1 rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-3 py-1.5 text-xs outline-none"
                  />
                  <button
                    type="button"
                    disabled={saving || !saveName.trim()}
                    onClick={async () => {
                      setError(null);
                      setSaving(true);
                      try {
                        const created = await api.saveAsTemplate({
                          page_id: activePage.id,
                          name: saveName.trim(),
                          category: t('templates.customCategory'),
                          icon: activePage.icon || '📄',
                        });
                        await load(created.id);
                      } catch (err) {
                        setError(err instanceof Error ? err.message : t('templates.errSave'));
                      } finally {
                        setSaving(false);
                      }
                    }}
                    className="px-3 py-1.5 rounded-lg bg-slate-800 dark:bg-zinc-200 text-white dark:text-zinc-900 text-xs font-medium disabled:opacity-50"
                  >
                    {saving ? t('common.saving') : t('common.save')}
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
