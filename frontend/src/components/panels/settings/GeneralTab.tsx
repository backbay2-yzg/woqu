import React, { useEffect, useState } from 'react';
import { Globe, Monitor, Moon, RefreshCw, Sun, Trash2 } from 'lucide-react';
import { api } from '@/lib/api';
import { formatBytes } from '@/lib/format';
import { useI18n, type Locale } from '@/lib/i18n';
import { useAppStore, type ThemeMode } from '@/stores/appStore';

interface GeneralTabProps {
  open: boolean;
  showMsg: (text: string, isError?: boolean) => void;
}

export const GeneralTab: React.FC<GeneralTabProps> = ({ open, showMsg }) => {
  const { locale, setLocale, t } = useI18n();
  const authStatus = useAppStore((s) => s.authStatus);
  const setAuthStatus = useAppStore((s) => s.setAuthStatus);
  const theme = useAppStore((s) => s.theme);
  const setTheme = useAppStore((s) => s.setTheme);

  const [wsName, setWsName] = useState(authStatus?.workspace_name || t('sidebar.defaultWorkspace'));
  const [wsIcon, setWsIcon] = useState(authStatus?.workspace_icon || '✨');
  const [reindexing, setReindexing] = useState(false);
  const [cleaning, setCleaning] = useState(false);
  const [cleanupNotice, setCleanupNotice] = useState<{ text: string; isError?: boolean } | null>(null);
  const [reindexNotice, setReindexNotice] = useState<{ text: string; isError?: boolean } | null>(null);

  useEffect(() => {
    if (!open) return;
    setWsName(authStatus?.workspace_name || t('sidebar.defaultWorkspace'));
    setWsIcon(authStatus?.workspace_icon || '✨');
    setCleanupNotice(null);
    setReindexNotice(null);
  }, [open, authStatus]);

  const themeOptions: Array<{ value: ThemeMode; label: string; icon: React.ReactNode }> = [
    { value: 'light', label: t('settings.general.themeLight'), icon: <Sun className="w-3.5 h-3.5" /> },
    { value: 'dark', label: t('settings.general.themeDark'), icon: <Moon className="w-3.5 h-3.5" /> },
    { value: 'system', label: t('settings.general.themeSystem'), icon: <Monitor className="w-3.5 h-3.5" /> },
  ];

  const langOptions: Array<{ value: Locale; label: string }> = [
    { value: 'zh-CN', label: t('settings.general.langZh') },
    { value: 'en', label: t('settings.general.langEn') },
  ];

  const handleSaveAppearance = async () => {
    if (!wsName.trim()) {
      showMsg(t('auth.errEmptyWorkspaceName'), true);
      return;
    }
    try {
      const res = await api.updateSettings({
        workspace_name: wsName.trim(),
        workspace_icon: wsIcon.trim() || '✨',
      });
      setAuthStatus(res.status);
      showMsg(t('settings.general.savedAppearance'));
    } catch (err) {
      showMsg(err instanceof Error ? err.message : t('settings.general.errAppearance'), true);
    }
  };

  const handleReindex = async () => {
    setReindexing(true);
    setReindexNotice(null);
    try {
      const r = await api.reindexSearch();
      const count = r.vectors_indexed ?? 0;
      const text = r.message || t('settings.general.reindexDone', { count });
      setReindexNotice({ text });
      showMsg(text);
    } catch (err) {
      const text = err instanceof Error ? err.message : t('settings.general.reindexErr');
      setReindexNotice({ text, isError: true });
      showMsg(text, true);
    } finally {
      setReindexing(false);
    }
  };

  const handleCleanupOrphans = async () => {
    setCleaning(true);
    setCleanupNotice(null);
    try {
      const res = await api.cleanupOrphanAssets();
      const text =
        res.deleted_count > 0
          ? t('settings.general.cleanupResult', {
              count: res.deleted_count,
              size: formatBytes(res.freed_bytes),
            })
          : t('settings.general.cleanupNone');
      setCleanupNotice({ text });
      showMsg(text);
    } catch (err) {
      const text = err instanceof Error ? err.message : t('settings.general.cleanupErr');
      setCleanupNotice({ text, isError: true });
      showMsg(text, true);
    } finally {
      setCleaning(false);
    }
  };

  return (
    <div className="space-y-6 max-w-xl">
      {/* Theme selector */}
      <div>
        <label className="block font-medium text-slate-500 mb-1.5">{t('settings.general.themeLabel')}</label>
        <div className="flex flex-wrap gap-2">
          {themeOptions.map((opt) => (
            <button
              key={opt.value}
              type="button"
              onClick={() => setTheme(opt.value)}
              className={`inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl border transition ${
                theme === opt.value
                  ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/60 text-blue-700 dark:text-blue-300 font-medium'
                  : 'border-slate-200 dark:border-zinc-700 hover:bg-slate-50 dark:hover:bg-zinc-800'
              }`}
            >
              {opt.icon}
              <span>{opt.label}</span>
            </button>
          ))}
        </div>
      </div>

      {/* Language switcher */}
      <div>
        <label className="block font-medium text-slate-500 mb-1.5">{t('settings.general.languageLabel')}</label>
        <div className="flex flex-wrap gap-2">
          {langOptions.map((opt) => (
            <button
              key={opt.value}
              type="button"
              onClick={() => setLocale(opt.value)}
              className={`inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl border transition ${
                locale === opt.value
                  ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/60 text-blue-700 dark:text-blue-300 font-medium'
                  : 'border-slate-200 dark:border-zinc-700 hover:bg-slate-50 dark:hover:bg-zinc-800'
              }`}
            >
              <Globe className="w-3.5 h-3.5" />
              <span>{opt.label}</span>
            </button>
          ))}
        </div>
      </div>

      {/* Workspace branding */}
      <div className="rounded-xl border border-slate-200 dark:border-zinc-800 p-4 space-y-3">
        <div className="font-semibold">{t('settings.general.workspaceSection')}</div>
        <div className="grid grid-cols-4 gap-3">
          <div>
            <label className="block font-medium text-slate-500 mb-1">{t('settings.general.icon')}</label>
            <input
              value={wsIcon}
              onChange={(e) => setWsIcon(e.target.value)}
              className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-1.5 text-center text-base"
            />
          </div>
          <div className="col-span-3">
            <label className="block font-medium text-slate-500 mb-1">{t('settings.general.workspaceName')}</label>
            <input
              value={wsName}
              onChange={(e) => setWsName(e.target.value)}
              className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-1.5"
            />
          </div>
        </div>

        <button
          type="button"
          onClick={() => void handleSaveAppearance()}
          className="px-4 py-2 rounded-xl bg-blue-600 text-white font-medium hover:bg-blue-700 transition"
        >
          {t('settings.general.saveAppearance')}
        </button>
      </div>

      {/* Maintenance: Search Reindex & Orphan Asset GC */}
      <div className="rounded-xl border border-slate-200 dark:border-zinc-800 p-4 space-y-4">
        <div className="font-semibold">{t('settings.general.maintenanceSection')}</div>

        <div className="flex flex-wrap items-center justify-between gap-3 pb-3 border-b border-slate-100 dark:border-zinc-800">
          <div className="space-y-0.5 flex-1 min-w-[200px]">
            <div className="font-medium">{t('settings.general.reindexTitle')}</div>
            <div className="text-[11px] text-slate-400">{t('settings.general.reindexDesc')}</div>
            {reindexNotice && (
              <div
                className={`text-[11px] pt-1 ${
                  reindexNotice.isError ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-600 dark:text-emerald-400'
                }`}
              >
                {reindexNotice.text}
              </div>
            )}
          </div>
          <button
            type="button"
            disabled={reindexing}
            onClick={() => void handleReindex()}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800 disabled:opacity-60 font-medium shrink-0"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${reindexing ? 'animate-spin' : ''}`} />
            {reindexing ? t('settings.general.reindexing') : t('settings.general.reindexBtn')}
          </button>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="space-y-0.5 flex-1 min-w-[200px]">
            <div className="font-medium">{t('settings.general.cleanupTitle')}</div>
            <div className="text-[11px] text-slate-400">{t('settings.general.cleanupDesc')}</div>
            {cleanupNotice && (
              <div
                className={`text-[11px] pt-1 ${
                  cleanupNotice.isError ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-600 dark:text-emerald-400'
                }`}
              >
                {cleanupNotice.text}
              </div>
            )}
          </div>
          <button
            type="button"
            disabled={cleaning}
            onClick={() => void handleCleanupOrphans()}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-rose-200 dark:border-rose-900/60 text-rose-600 dark:text-rose-300 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-60 font-medium shrink-0"
          >
            <Trash2 className="w-3.5 h-3.5" />
            {cleaning ? t('settings.general.cleaning') : t('settings.general.cleanupBtn')}
          </button>
        </div>
      </div>
    </div>
  );
};
