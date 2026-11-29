import React, { useEffect, useState } from 'react';
import { Globe, Sparkles, X } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import { toast } from '@/stores/toastStore';

interface WebClipperModalProps {
  open: boolean;
  onClose: () => void;
  onNavigatePage: (pageId: string) => void;
}

export const WebClipperModal: React.FC<WebClipperModalProps> = ({ open, onClose, onNavigatePage }) => {
  const { t } = useI18n();
  const loadTree = useAppStore((s) => s.loadTree);

  const [url, setUrl] = useState('');
  const [withAI, setWithAI] = useState(true);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setError(null);
    setLoading(false);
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

  const handleClip = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!url.trim() || loading) return;
    setLoading(true);
    setError(null);
    try {
      const res = await api.clipURL({ url: url.trim(), with_ai_summary: withAI });
      await loadTree();
      onNavigatePage(res.page.id);
      if (res.ai_warning) toast.info(res.ai_warning);
      setUrl('');
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : t('clipper.errClip'));
    } finally {
      setLoading(false);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('clipper.title')}
      onClick={onClose}
      className="fixed inset-0 z-50 bg-black/45 backdrop-blur-xs flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md rounded-2xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl overflow-hidden"
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-zinc-800">
          <div className="flex items-center gap-2 text-sm font-semibold">
            <Globe className="w-4 h-4 text-sky-500" />
            <span>{t('clipper.title')}</span>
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

        <form onSubmit={handleClip} className="p-5 space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-500 mb-1.5">{t('clipper.urlLabel')}</label>
            <input
              autoFocus
              type="url"
              required
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="https://example.com/article"
              className="w-full rounded-xl border border-slate-200 dark:border-zinc-700 bg-transparent px-3.5 py-2 text-sm outline-none focus:border-blue-500"
            />
          </div>

          <label className="flex items-center gap-2 text-xs text-slate-600 dark:text-zinc-300 cursor-pointer">
            <input type="checkbox" checked={withAI} onChange={(e) => setWithAI(e.target.checked)} />
            <Sparkles className="w-3.5 h-3.5 text-purple-500" />
            <span>{t('clipper.withAiSummary')}</span>
          </label>

          {error && (
            <div className="text-xs text-rose-600 bg-rose-50 dark:bg-rose-950/40 rounded-lg p-2.5">{error}</div>
          )}

          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-xl text-xs text-slate-500 hover:bg-slate-100 dark:hover:bg-zinc-800"
            >
              {t('common.cancel')}
            </button>
            <button
              type="submit"
              disabled={loading || !url.trim()}
              className="px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-xs font-medium"
            >
              {loading ? t('clipper.clipping') : t('clipper.clipBtn')}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
