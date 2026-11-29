import React, { useEffect, useState } from 'react';
import { RotateCcw, Trash2, X } from 'lucide-react';
import { api } from '@/lib/api';
import { formatLocalDateTime } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import type { Page } from '@/types';

interface TrashModalProps {
  open: boolean;
  onClose: () => void;
  onNavigatePage: (pageId: string) => void;
}

export const TrashModal: React.FC<TrashModalProps> = ({ open, onClose, onNavigatePage }) => {
  const { t } = useI18n();
  const loadTree = useAppStore((s) => s.loadTree);
  const [items, setItems] = useState<Page[]>([]);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = async () => {
    try {
      const list = await api.getTrashPages();
      setItems(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('trash.errLoad'));
    }
  };

  useEffect(() => {
    if (open) {
      setError(null);
      void load();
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

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('trash.title')}
      onClick={onClose}
      className="fixed inset-0 z-50 bg-black/45 backdrop-blur-xs flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-lg rounded-2xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl overflow-hidden flex flex-col max-h-[75vh]"
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-zinc-800">
          <div className="flex items-center gap-2 text-sm font-semibold">
            <Trash2 className="w-4 h-4 text-rose-500" />
            <span>{t('trash.titleCount', { count: items.length })}</span>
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

        <div className="flex-1 overflow-y-auto p-3 space-y-1.5">
          {error && (
            <div className="rounded-lg bg-rose-50 dark:bg-rose-950/40 text-rose-600 dark:text-rose-300 px-3 py-2 text-xs">
              {error}
            </div>
          )}
          {items.length === 0 ? (
            <div className="text-xs text-slate-400 text-center py-12">{t('trash.empty')}</div>
          ) : (
            items.map((p) => (
              <div
                key={p.id}
                className="flex items-center justify-between gap-3 px-3 py-2.5 rounded-xl border border-slate-100 dark:border-zinc-800 hover:bg-slate-50 dark:hover:bg-zinc-800/50"
              >
                <div className="min-w-0">
                  <div className="text-xs font-medium flex items-center gap-1.5 truncate">
                    <span>{p.icon || '📄'}</span>
                    <span className="truncate">{p.title}</span>
                  </div>
                  {p.trashed_at && (
                    <div className="text-[10px] text-slate-400">
                      {t('trash.deletedAt', { time: formatLocalDateTime(p.trashed_at) })}
                    </div>
                  )}
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    disabled={busyId === p.id}
                    onClick={async () => {
                      setError(null);
                      setBusyId(p.id);
                      try {
                        await api.restorePage(p.id);
                        await loadTree();
                        await load();
                        onNavigatePage(p.id);
                      } catch (err) {
                        setError(err instanceof Error ? err.message : t('trash.errRestore'));
                      } finally {
                        setBusyId(null);
                      }
                    }}
                    className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-blue-50 dark:bg-blue-950/50 text-blue-600 dark:text-blue-300 text-xs hover:bg-blue-100 disabled:opacity-50"
                  >
                    <RotateCcw className="w-3 h-3" />
                    {t('trash.restore')}
                  </button>
                  <button
                    type="button"
                    disabled={busyId === p.id}
                    onClick={async () => {
                      if (!window.confirm(t('trash.confirmDelete', { title: p.title }))) return;
                      setError(null);
                      setBusyId(p.id);
                      try {
                        await api.permanentDeletePage(p.id);
                        await load();
                      } catch (err) {
                        setError(err instanceof Error ? err.message : t('trash.errDelete'));
                      } finally {
                        setBusyId(null);
                      }
                    }}
                    className="px-2 py-1 rounded-lg text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 text-xs disabled:opacity-50"
                  >
                    {t('trash.permanentDelete')}
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
};
