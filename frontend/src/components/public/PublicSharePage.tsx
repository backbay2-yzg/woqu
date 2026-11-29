import React, { Suspense, lazy, useEffect, useState } from 'react';
import { useParams } from 'react-router-dom';
import { Globe, Lock, Moon, Sun } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import type { DatabaseFull, PublicSharePayload } from '@/types';
import { BlockEditor } from '../editor/BlockEditor';
import { AiSummaryCard } from '../editor/AiSummaryCard';

const DatabaseContainer = lazy(() =>
  import('../database/DatabaseContainer').then((m) => ({ default: m.DatabaseContainer })),
);

export const PublicSharePage: React.FC = () => {
  const { locale, toggleLocale, t } = useI18n();
  const { token = '' } = useParams();
  const resolvedTheme = useAppStore((s) => s.resolvedTheme);
  const toggleTheme = useAppStore((s) => s.toggleTheme);

  const [payload, setPayload] = useState<PublicSharePayload | null>(null);
  const [password, setPassword] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let active = true;
    setLoading(true);
    setPayload(null);
    setError(null);
    api
      .getPublicShare(token)
      .then((res) => {
        if (active) setPayload(res);
      })
      .catch((err) => {
        if (active) setError(err instanceof Error ? err.message : t('publicShare.invalidOrExpired'));
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [token]);

  const handleUnlock = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      const res = await api.verifyPublicShare(token, password);
      setPayload(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('publicShare.wrongPassword'));
    }
  };

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center text-sm text-slate-400">
        {t('publicShare.loading')}
      </div>
    );
  }

  if (error && !payload) {
    return (
      <div className="min-h-screen flex items-center justify-center p-4">
        <div className="rounded-2xl border border-slate-200 dark:border-zinc-800 p-8 text-center space-y-2 max-w-md">
          <div className="text-3xl">🔒</div>
          <div className="text-base font-semibold">{t('publicShare.unavailableTitle')}</div>
          <div className="text-xs text-slate-500">{error}</div>
        </div>
      </div>
    );
  }

  if (payload?.needs_password) {
    return (
      <div className="min-h-screen relative flex items-center justify-center p-4 bg-slate-50 dark:bg-[#191919]">
        <button
          type="button"
          onClick={toggleLocale}
          title={t('common.languageToggleTitle')}
          className="fixed top-4 right-4 inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-xs font-medium text-slate-600 dark:text-zinc-300 hover:border-blue-400"
        >
          <Globe className="w-3.5 h-3.5 text-blue-500" />
          <span>{locale === 'zh-CN' ? '中 / EN' : 'EN / 中'}</span>
        </button>

        <form
          onSubmit={handleUnlock}
          className="w-full max-w-sm rounded-2xl border border-slate-200 dark:border-zinc-800 bg-white dark:bg-zinc-900 shadow-xl p-6 space-y-4"
        >
          <div className="text-center space-y-1">
            <div className="text-2xl">{payload.icon || '📄'}</div>
            <h1 className="text-base font-bold">{payload.title || t('publicShare.protectedTitle')}</h1>
            <p className="text-xs text-slate-400">{t('publicShare.enterPasswordDesc')}</p>
          </div>
          <div className="relative">
            <Lock className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              autoFocus
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={t('publicShare.enterPasswordPlaceholder')}
              className="w-full rounded-xl border border-slate-200 dark:border-zinc-700 bg-transparent pl-9 pr-3 py-2 text-sm outline-none"
            />
          </div>
          {error && <div className="text-xs text-rose-500">{error}</div>}
          <button
            type="submit"
            className="w-full py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium"
          >
            {t('publicShare.unlockBtn')}
          </button>
        </form>
      </div>
    );
  }

  const page = payload?.page;
  if (!page) return null;

  const inlineMap = new Map<string, DatabaseFull>();
  for (const d of payload.inline_databases || []) {
    inlineMap.set(d.database.id, d);
  }

  return (
    <div className="min-h-screen bg-white dark:bg-[#191919]">
      <header className="sticky top-0 z-20 flex items-center justify-between px-6 py-3 border-b border-slate-200/80 dark:border-zinc-800 bg-white/85 dark:bg-[#191919]/85 backdrop-blur">
        <div className="flex items-center gap-2 text-sm font-medium truncate">
          <span>{page.icon || '📄'}</span>
          <span className="truncate">{page.title}</span>
          <span className="px-2 py-0.5 rounded-full bg-slate-100 dark:bg-zinc-800 text-[10px] text-slate-500 shrink-0">
            {t('publicShare.readonlyBadge')}
          </span>
        </div>
        <div className="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            onClick={toggleLocale}
            title={t('common.languageToggleTitle')}
            className="px-2 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 text-[11px] font-medium text-slate-500 dark:text-zinc-300 hover:bg-slate-100 dark:hover:bg-zinc-800"
          >
            {locale === 'zh-CN' ? 'EN' : '中'}
          </button>
          <button
            type="button"
            onClick={toggleTheme}
            title={t('sidebar.toggleTheme')}
            className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
          >
            {resolvedTheme === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
          </button>
        </div>
      </header>

      <main className={`${page.is_full_width || page.is_database ? 'max-w-6xl' : 'max-w-3xl'} mx-auto px-6 py-10 space-y-6`}>
        <h1 className="text-3xl font-bold flex items-center gap-3">
          <span>{page.icon}</span>
          <span>{page.title}</span>
        </h1>

        {page.summary && (
          <AiSummaryCard
            pageId={page.id}
            initialSummary={page.summary}
            readonly
            onSavedSummary={() => {}}
          />
        )}

        {page.is_database && payload.database ? (
          <Suspense fallback={<div className="py-8 text-center text-xs text-slate-400">{t('workspace.loadingDatabase')}</div>}>
            <DatabaseContainer databaseId={payload.database.database.id} initialData={payload.database} readonly />
          </Suspense>
        ) : (
          <BlockEditor
            key={page.id}
            pageId={page.id}
            initialContent={page.content_json}
            editable={false}
            renderInlineDatabase={(dbId) => {
              const initDB = inlineMap.get(dbId);
              return initDB ? (
                <Suspense fallback={<div className="py-6 text-center text-xs text-slate-400">{t('workspace.loadingDatabase')}</div>}>
                  <DatabaseContainer databaseId={dbId} initialData={initDB} readonly />
                </Suspense>
              ) : null;
            }}
          />
        )}
      </main>
    </div>
  );
};
