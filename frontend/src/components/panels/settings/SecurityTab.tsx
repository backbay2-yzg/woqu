import React, { useEffect, useState } from 'react';
import { LogOut } from 'lucide-react';
import { api } from '@/lib/api';
import { utf8ByteLength } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';

interface SecurityTabProps {
  open: boolean;
  onCloseModal: () => void;
  showMsg: (text: string, isError?: boolean) => void;
}

export const SecurityTab: React.FC<SecurityTabProps> = ({ open, onCloseModal, showMsg }) => {
  const { t } = useI18n();
  const authStatus = useAppStore((s) => s.authStatus);
  const setAuthStatus = useAppStore((s) => s.setAuthStatus);

  const [localNoAuth, setLocalNoAuth] = useState(Boolean(authStatus?.local_no_auth));
  const [disablePass, setDisablePass] = useState('');
  const [curPass, setCurPass] = useState('');
  const [newPass, setNewPass] = useState('');

  useEffect(() => {
    if (!open) return;
    setLocalNoAuth(Boolean(authStatus?.local_no_auth));
    setDisablePass('');
    setCurPass('');
    setNewPass('');
  }, [open, authStatus]);

  return (
    <div className="space-y-6 max-w-md">
      <div className="rounded-xl border border-slate-200 dark:border-zinc-800 p-4 space-y-3">
        <div className="font-semibold">{t('settings.security.localNoAuthTitle')}</div>
        <label className="flex items-center gap-2 cursor-pointer">
          <input
            type="checkbox"
            checked={localNoAuth}
            onChange={(e) => setLocalNoAuth(e.target.checked)}
          />
          <span>{t('settings.security.localNoAuthCheck')}</span>
        </label>
        {!localNoAuth && (
          <input
            type="password"
            value={disablePass}
            onChange={(e) => setDisablePass(e.target.value)}
            placeholder={t('settings.security.disablePassPlaceholder')}
            className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-1.5"
          />
        )}
        <button
          type="button"
          onClick={async () => {
            if (!localNoAuth && disablePass) {
              if (disablePass.length < 8) {
                showMsg(t('auth.errPasswordTooShort'), true);
                return;
              }
              if (utf8ByteLength(disablePass) > 72) {
                showMsg(t('auth.errPasswordTooLong'), true);
                return;
              }
            }
            try {
              const res = await api.updateSettings({
                local_no_auth: localNoAuth,
                password_for_disable: disablePass,
              });
              setAuthStatus(res.status);
              setDisablePass('');
              showMsg(t('settings.security.securityModeUpdated'));
            } catch (err) {
              showMsg(err instanceof Error ? err.message : t('settings.security.updateFailed'), true);
            }
          }}
          className="px-3.5 py-1.5 rounded-lg bg-slate-900 dark:bg-zinc-100 text-white dark:text-zinc-900 font-medium"
        >
          {t('settings.security.applySecurityMode')}
        </button>
      </div>

      <div className="rounded-xl border border-slate-200 dark:border-zinc-800 p-4 space-y-3">
        <div className="font-semibold">{t('settings.security.changePassTitle')}</div>
        <input
          type="password"
          value={curPass}
          onChange={(e) => setCurPass(e.target.value)}
          placeholder={t('settings.security.curPassPlaceholder')}
          className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-1.5"
        />
        <input
          type="password"
          value={newPass}
          onChange={(e) => setNewPass(e.target.value)}
          placeholder={t('settings.security.newPassPlaceholder')}
          className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-1.5"
        />
        <button
          type="button"
          onClick={async () => {
            if (newPass.length < 8) {
              showMsg(t('settings.security.errNewPassShort'), true);
              return;
            }
            if (utf8ByteLength(newPass) > 72) {
              showMsg(t('settings.security.errNewPassLong'), true);
              return;
            }
            try {
              await api.changePassword(curPass, newPass);
              setCurPass('');
              setNewPass('');
              showMsg(t('settings.security.passUpdated'));
            } catch (err) {
              showMsg(err instanceof Error ? err.message : t('settings.security.errChangePass'), true);
            }
          }}
          className="px-3.5 py-1.5 rounded-lg bg-blue-600 text-white font-medium hover:bg-blue-700"
        >
          {t('settings.security.updatePassBtn')}
        </button>
      </div>

      {!authStatus?.local_no_auth && (
        <div className="rounded-xl border border-rose-200/70 dark:border-rose-900/50 p-4 space-y-2.5">
          <div className="font-semibold">{t('settings.security.sessionTitle')}</div>
          <div className="text-[11px] text-slate-400">{t('settings.security.sessionDesc')}</div>
          <button
            type="button"
            onClick={async () => {
              try {
                await api.authLogout();
                onCloseModal();
                if (authStatus) setAuthStatus({ ...authStatus, authenticated: false });
              } catch (err) {
                showMsg(err instanceof Error ? err.message : t('sidebar.errLogout'), true);
              }
            }}
            className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-lg bg-rose-600 hover:bg-rose-700 text-white font-medium"
          >
            <LogOut className="w-3.5 h-3.5" />
            {t('settings.security.signOutBtn')}
          </button>
        </div>
      )}
    </div>
  );
};
