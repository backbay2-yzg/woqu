import React, { useEffect, useState } from 'react';
import { Archive, Download, FileCode2, FileText, Printer, Upload, X } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import { toast } from '@/stores/toastStore';

interface ImportExportModalProps {
  open: boolean;
  onClose: () => void;
  onNavigatePage: (pageId: string) => void;
}

export const ImportExportModal: React.FC<ImportExportModalProps> = ({ open, onClose, onNavigatePage }) => {
  const { t } = useI18n();
  const activePage = useAppStore((s) => s.activePage);
  const loadTree = useAppStore((s) => s.loadTree);
  const refreshActivePage = useAppStore((s) => s.refreshActivePage);

  const [busy, setBusy] = useState<string | null>(null);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setStatusMsg(null);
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

  const handleDownloadBackup = async () => {
    if (busy !== null) return;
    setBusy('backup');
    setStatusMsg(null);
    try {
      const { blob, filename } = await api.downloadBackup();
      const objectUrl = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = objectUrl;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000);
      setStatusMsg(t('io.backupStarted', { filename }));
      toast.success(t('io.backupToast'));
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('io.backupFailed');
      setStatusMsg(msg);
      toast.error(msg);
    } finally {
      setBusy(null);
    }
  };

  const handleImportMD = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files || []);
    e.target.value = '';
    if (files.length === 0) return;
    setBusy('md');
    setStatusMsg(null);
    try {
      const res = await api.importMarkdown(files);
      await loadTree();
      if (res.page_ids?.[0]) onNavigatePage(res.page_ids[0]);
      setStatusMsg(t('io.mdImported', { count: res.pages_created }));
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : t('io.importFailed'));
    } finally {
      setBusy(null);
    }
  };

  const handleImportNotionZip = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setBusy('notion');
    setStatusMsg(null);
    try {
      const res = await api.importNotionZip(file);
      await loadTree();
      if (res.page_ids?.[0]) onNavigatePage(res.page_ids[0]);
      setStatusMsg(
        t('io.notionImported', {
          pages: res.pages_created,
          dbs: res.databases_created,
          assets: res.assets_imported,
        }),
      );
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : t('io.notionFailed'));
    } finally {
      setBusy(null);
    }
  };

  const handleRestoreBackup = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    if (!window.confirm(t('io.confirmRestore'))) return;
    setBusy('restore');
    setStatusMsg(null);
    try {
      await api.restoreBackup(file);
      await refreshActivePage();
      setStatusMsg(t('io.restoreSuccess'));
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : t('io.restoreFailed'));
    } finally {
      setBusy(null);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('io.title')}
      onClick={onClose}
      className="fixed inset-0 z-50 bg-black/45 backdrop-blur-xs flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-xl rounded-2xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl overflow-hidden"
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-zinc-800">
          <div className="flex items-center gap-2 text-sm font-semibold">
            <Archive className="w-4 h-4 text-blue-600" />
            <span>{t('io.title')}</span>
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

        <div className="p-5 space-y-5 text-xs">
          {/* Export current page */}
          <section className="space-y-2.5">
            <div className="font-semibold text-slate-600 dark:text-zinc-300">{t('io.exportSection')}</div>
            {activePage ? (
              <div className="grid grid-cols-3 gap-2.5">
                <a
                  href={`/api/v1/pages/${activePage.id}/export/markdown`}
                  className="flex flex-col items-center gap-1.5 p-3 rounded-xl border border-slate-200 dark:border-zinc-700 hover:border-blue-400 hover:bg-blue-50/40 dark:hover:bg-blue-950/20 transition text-center"
                >
                  <FileText className="w-5 h-5 text-blue-600" />
                  <span className="font-medium">{t('io.exportMarkdown')}</span>
                </a>
                <a
                  href={`/api/v1/pages/${activePage.id}/export/html`}
                  className="flex flex-col items-center gap-1.5 p-3 rounded-xl border border-slate-200 dark:border-zinc-700 hover:border-blue-400 hover:bg-blue-50/40 dark:hover:bg-blue-950/20 transition text-center"
                >
                  <FileCode2 className="w-5 h-5 text-emerald-600" />
                  <span className="font-medium">{t('io.exportHtml')}</span>
                </a>
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    window.setTimeout(() => window.print(), 150);
                  }}
                  className="flex flex-col items-center gap-1.5 p-3 rounded-xl border border-slate-200 dark:border-zinc-700 hover:border-blue-400 hover:bg-blue-50/40 dark:hover:bg-blue-950/20 transition text-center"
                >
                  <Printer className="w-5 h-5 text-purple-600" />
                  <span className="font-medium">{t('io.exportPdf')}</span>
                </button>
              </div>
            ) : (
              <div className="text-slate-400">{t('io.noActivePage')}</div>
            )}
          </section>

          {/* Import */}
          <section className="space-y-2.5 pt-3 border-t border-slate-100 dark:border-zinc-800">
            <div className="font-semibold text-slate-600 dark:text-zinc-300">{t('io.importSection')}</div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label className="cursor-pointer flex items-center gap-2.5 p-3 rounded-xl border border-dashed border-slate-300 dark:border-zinc-700 hover:border-blue-400 transition">
                <Upload className="w-4 h-4 text-blue-600 shrink-0" />
                <div>
                  <div className="font-medium">{busy === 'md' ? t('io.importing') : t('io.importMarkdown')}</div>
                  <div className="text-[11px] text-slate-400">{t('io.importMarkdownHint')}</div>
                </div>
                <input
                  type="file"
                  accept=".md,.markdown,text/markdown"
                  multiple
                  disabled={busy !== null}
                  className="hidden"
                  onChange={handleImportMD}
                />
              </label>

              <label className="cursor-pointer flex items-center gap-2.5 p-3 rounded-xl border border-dashed border-slate-300 dark:border-zinc-700 hover:border-purple-400 transition">
                <Archive className="w-4 h-4 text-purple-600 shrink-0" />
                <div>
                  <div className="font-medium">{busy === 'notion' ? t('io.parsing') : t('io.importNotion')}</div>
                  <div className="text-[11px] text-slate-400">{t('io.importNotionHint')}</div>
                </div>
                <input
                  type="file"
                  accept=".zip"
                  disabled={busy !== null}
                  className="hidden"
                  onChange={handleImportNotionZip}
                />
              </label>
            </div>
          </section>

          {/* Full Backup */}
          <section className="space-y-2.5 pt-3 border-t border-slate-100 dark:border-zinc-800">
            <div className="font-semibold text-slate-600 dark:text-zinc-300">{t('io.backupSection')}</div>
            <div className="flex flex-wrap gap-2.5">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void handleDownloadBackup()}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-slate-900 dark:bg-zinc-100 text-white dark:text-zinc-900 font-medium hover:opacity-90 disabled:opacity-50"
              >
                <Download className="w-3.5 h-3.5" />
                {busy === 'backup' ? t('io.packingBackup') : t('io.downloadBackup')}
              </button>
              <label className="cursor-pointer inline-flex items-center gap-1.5 px-4 py-2 rounded-xl border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800 font-medium">
                <Upload className="w-3.5 h-3.5" />
                <span>{busy === 'restore' ? t('io.restoring') : t('io.restoreBackup')}</span>
                <input
                  type="file"
                  accept=".zip"
                  disabled={busy !== null}
                  className="hidden"
                  onChange={handleRestoreBackup}
                />
              </label>
            </div>
          </section>

          {statusMsg && (
            <div className="rounded-xl bg-blue-50 dark:bg-blue-950/40 text-blue-700 dark:text-blue-200 p-3">
              {statusMsg}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
