import React, { useState } from 'react';
import { Globe, Lock, Sparkles } from 'lucide-react';
import { api } from '@/lib/api';
import { utf8ByteLength } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import type { AuthStatus } from '@/types';

interface AuthPagesProps {
  status: AuthStatus;
}

export const AuthPages: React.FC<AuthPagesProps> = ({ status }) => {
  const { locale, toggleLocale, t } = useI18n();
  const setAuthStatus = useAppStore((s) => s.setAuthStatus);

  const [workspaceName, setWorkspaceName] = useState(() => t('auth.defaultWorkspaceName'));
  const [workspaceIcon, setWorkspaceIcon] = useState('✨');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [localNoAuth, setLocalNoAuth] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSetup = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    const trimmedName = workspaceName.trim();
    if (!trimmedName) {
      setError(t('auth.errEmptyWorkspaceName'));
      return;
    }
    if (!localNoAuth) {
      if (password.length < 8) {
        setError(t('auth.errPasswordTooShort'));
        return;
      }
      if (utf8ByteLength(password) > 72) {
        setError(t('auth.errPasswordTooLong'));
        return;
      }
      if (password !== confirmPassword) {
        setError(t('auth.errPasswordMismatch'));
        return;
      }
    }
    setLoading(true);
    try {
      const next = await api.authSetup({
        password,
        workspace_name: trimmedName,
        workspace_icon: workspaceIcon.trim() || '✨',
        local_no_auth: localNoAuth,
      });
      setAuthStatus(next);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('auth.errSetupFailed'));
    } finally {
      setLoading(false);
    }
  };

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setLoading(true);
    try {
      const next = await api.authLogin(password);
      setAuthStatus(next);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('auth.errLoginFailed'));
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen relative flex items-center justify-center bg-gradient-to-br from-slate-50 via-blue-50/40 to-indigo-50/40 dark:from-[#161616] dark:via-[#1b1b1d] dark:to-[#191919] p-4">
      <button
        type="button"
        onClick={toggleLocale}
        title={t('common.languageToggleTitle')}
        className="fixed top-4 right-4 inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white/90 dark:bg-zinc-900/90 backdrop-blur text-xs font-medium text-slate-600 dark:text-zinc-300 hover:border-blue-400 shadow-xs transition"
      >
        <Globe className="w-3.5 h-3.5 text-blue-500" />
        <span>{locale === 'zh-CN' ? '中 / EN' : 'EN / 中'}</span>
      </button>

      <div className="w-full max-w-md rounded-3xl border border-slate-200 dark:border-zinc-800 bg-white dark:bg-zinc-900 shadow-2xl p-7 space-y-6">
        <div className="text-center space-y-2">
          <div className="w-12 h-12 mx-auto rounded-2xl bg-blue-50 dark:bg-blue-950/50 flex items-center justify-center text-2xl">
            {status.initialized ? status.workspace_icon : '✨'}
          </div>
          <h1 className="text-xl font-bold">
            {status.initialized ? status.workspace_name : t('auth.welcomeTitle')}
          </h1>
          <p className="text-xs text-slate-500 dark:text-zinc-400">
            {status.initialized ? t('auth.loginSubtitle') : t('auth.setupSubtitle')}
          </p>
        </div>

        {!status.initialized ? (
          <form onSubmit={handleSetup} className="space-y-4 text-xs">
            <div className="grid grid-cols-4 gap-3">
              <div>
                <label className="block text-slate-500 mb-1">{t('auth.icon')}</label>
                <input
                  value={workspaceIcon}
                  onChange={(e) => setWorkspaceIcon(e.target.value)}
                  className="w-full rounded-xl border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-2 text-center text-base outline-none"
                />
              </div>
              <div className="col-span-3">
                <label className="block text-slate-500 mb-1">{t('auth.workspaceName')}</label>
                <input
                  value={workspaceName}
                  onChange={(e) => setWorkspaceName(e.target.value)}
                  required
                  className="w-full rounded-xl border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-2 text-sm outline-none focus:border-blue-500"
                />
              </div>
            </div>

            <label className="flex items-center gap-2 rounded-xl border border-slate-200 dark:border-zinc-800 p-3 cursor-pointer">
              <input
                type="checkbox"
                checked={localNoAuth}
                onChange={(e) => setLocalNoAuth(e.target.checked)}
              />
              <span>{t('auth.localNoAuthLabel')}</span>
            </label>

            {!localNoAuth && (
              <>
                <div>
                  <label className="block text-slate-500 mb-1">{t('auth.setPassword')}</label>
                  <input
                    type="password"
                    required
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={t('auth.passwordPlaceholder')}
                    className="w-full rounded-xl border border-slate-200 dark:border-zinc-700 bg-transparent px-3.5 py-2 text-sm outline-none focus:border-blue-500"
                  />
                </div>
                <div>
                  <label className="block text-slate-500 mb-1">{t('auth.confirmPassword')}</label>
                  <input
                    type="password"
                    required
                    value={confirmPassword}
                    onChange={(e) => setConfirmPassword(e.target.value)}
                    placeholder={t('auth.confirmPasswordPlaceholder')}
                    className="w-full rounded-xl border border-slate-200 dark:border-zinc-700 bg-transparent px-3.5 py-2 text-sm outline-none focus:border-blue-500"
                  />
                </div>
              </>
            )}

            {error && <div className="text-rose-600 bg-rose-50 dark:bg-rose-950/40 p-2.5 rounded-xl">{error}</div>}

            <button
              type="submit"
              disabled={loading}
              className="w-full flex items-center justify-center gap-2 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-sm font-medium transition"
            >
              <Sparkles className="w-4 h-4" />
              {loading ? t('auth.initializing') : t('auth.createWorkspace')}
            </button>
          </form>
        ) : (
          <form onSubmit={handleLogin} className="space-y-4 text-xs">
            <div>
              <label className="block text-slate-500 mb-1.5">{t('auth.loginPassword')}</label>
              <div className="relative">
                <Lock className="w-4 h-4 text-slate-400 absolute left-3.5 top-1/2 -translate-y-1/2" />
                <input
                  autoFocus
                  type="password"
                  required
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder={t('auth.enterPasswordPlaceholder')}
                  className="w-full rounded-xl border border-slate-200 dark:border-zinc-700 bg-transparent pl-10 pr-4 py-2.5 text-sm outline-none focus:border-blue-500"
                />
              </div>
            </div>

            {error && <div className="text-rose-600 bg-rose-50 dark:bg-rose-950/40 p-2.5 rounded-xl">{error}</div>}

            <button
              type="submit"
              disabled={loading}
              className="w-full py-2.5 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-sm font-medium transition"
            >
              {loading ? t('auth.verifying') : t('auth.unlockWorkspace')}
            </button>
          </form>
        )}
      </div>
    </div>
  );
};
