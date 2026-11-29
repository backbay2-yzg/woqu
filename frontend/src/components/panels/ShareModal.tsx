import React, { useEffect, useRef, useState } from 'react';
import { Check, Copy, ExternalLink, Globe, Lock, Share2, Trash2, X } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import type { PublicShare } from '@/types';

interface ShareModalProps {
  open: boolean;
  pageId: string;
  pageTitle: string;
  onClose: () => void;
}

export const ShareModal: React.FC<ShareModalProps> = ({ open, pageId, pageTitle, onClose }) => {
  const { t } = useI18n();
  const [share, setShare] = useState<PublicShare | null>(null);
  const [isActive, setIsActive] = useState(true);
  const [password, setPassword] = useState('');
  const [clearPassword, setClearPassword] = useState(false);
  const [expiresAt, setExpiresAt] = useState('');
  const [copied, setCopied] = useState(false);
  const [saving, setSaving] = useState(false);
  const [revoking, setRevoking] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const copyTimerRef = useRef<number | null>(null);

  const load = async () => {
    setError(null);
    try {
      const res = await api.getPageShare(pageId);
      setShare(res.share);
      if (res.share) {
        setIsActive(res.share.is_active);
        setExpiresAt(res.share.expires_at ? res.share.expires_at.slice(0, 10) : '');
      } else {
        setIsActive(true);
        setExpiresAt('');
      }
      setPassword('');
      setClearPassword(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('share.errLoad'));
    }
  };

  useEffect(() => {
    if (open && pageId) void load();
  }, [open, pageId]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current) window.clearTimeout(copyTimerRef.current);
    };
  }, []);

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

  const shareURL = share ? `${window.location.origin}/share/${share.token}` : '';

  const handleSave = async () => {
    setError(null);
    let expISO: string | null = null;
    if (expiresAt) {
      const parsedDate = new Date(`${expiresAt}T23:59:59Z`);
      if (Number.isNaN(parsedDate.getTime())) {
        setError(t('share.errInvalidDate'));
        return;
      }
      expISO = parsedDate.toISOString();
    }
    setSaving(true);
    try {
      const res = await api.putPageShare(pageId, {
        password: password.trim(),
        clear_password: clearPassword,
        expires_at: expISO,
        is_active: isActive,
      });
      setShare(res.share);
      setIsActive(res.share.is_active);
      setExpiresAt(res.share.expires_at ? res.share.expires_at.slice(0, 10) : '');
      setPassword('');
      setClearPassword(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('share.errSave'));
    } finally {
      setSaving(false);
    }
  };

  const handleRevoke = async () => {
    setError(null);
    setRevoking(true);
    try {
      await api.deletePageShare(pageId);
      setShare(null);
      setIsActive(true);
      setPassword('');
      setClearPassword(false);
      setExpiresAt('');
    } catch (err) {
      setError(err instanceof Error ? err.message : t('share.errRevoke'));
    } finally {
      setRevoking(false);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('share.title', { title: pageTitle })}
      onClick={onClose}
      className="fixed inset-0 z-50 bg-black/45 backdrop-blur-xs flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md rounded-2xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl overflow-hidden"
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-zinc-800">
          <div className="flex items-center gap-2 text-sm font-semibold truncate">
            <Share2 className="w-4 h-4 text-blue-600 shrink-0" />
            <span className="truncate">{t('share.title', { title: pageTitle })}</span>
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

        <div className="p-5 space-y-4 text-xs">
          {share ? (
            <div className="rounded-xl border border-blue-200 dark:border-blue-900/60 bg-blue-50/50 dark:bg-blue-950/20 p-3 space-y-2">
              <div className="flex items-center justify-between">
                <span className="inline-flex items-center gap-1.5 font-medium text-blue-700 dark:text-blue-300">
                  <Globe className="w-3.5 h-3.5" />
                  {share.is_active ? t('share.active') : t('share.paused')}
                </span>
                <span className="text-slate-400">{t('share.views', { count: share.view_count })}</span>
              </div>
              <div className="flex gap-1.5">
                <input
                  readOnly
                  value={shareURL}
                  className="flex-1 rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-2.5 py-1.5 font-mono text-[11px] outline-none"
                />
                <button
                  type="button"
                  onClick={() => {
                    navigator.clipboard?.writeText(shareURL).catch(() => {});
                    setCopied(true);
                    if (copyTimerRef.current) window.clearTimeout(copyTimerRef.current);
                    copyTimerRef.current = window.setTimeout(() => setCopied(false), 1500);
                  }}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-blue-600 text-white hover:bg-blue-700 shrink-0"
                >
                  {copied ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
                  {copied ? t('common.copied') : t('common.copy')}
                </button>
                <a
                  href={shareURL}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="p-1.5 rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 hover:bg-slate-100"
                  title={t('share.previewTitle')}
                >
                  <ExternalLink className="w-3.5 h-3.5" />
                </a>
              </div>
            </div>
          ) : (
            <div className="text-slate-500 dark:text-zinc-400 leading-relaxed">{t('share.emptyDesc')}</div>
          )}

          <div className="space-y-3">
            <label className="flex items-center justify-between cursor-pointer">
              <span className="font-medium">{t('share.enableAccess')}</span>
              <input
                type="checkbox"
                checked={isActive}
                onChange={(e) => setIsActive(e.target.checked)}
                className="w-4 h-4"
              />
            </label>

            <div>
              <label className="flex items-center gap-1.5 font-medium text-slate-600 dark:text-zinc-300 mb-1">
                <Lock className="w-3.5 h-3.5" />
                {t('share.passwordLabel')}
              </label>
              <input
                type="password"
                value={password}
                onChange={(e) => {
                  setPassword(e.target.value);
                  setClearPassword(false);
                }}
                placeholder={share?.has_password ? t('share.passwordOverwritePlaceholder') : t('share.passwordPlaceholder')}
                className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-1.5 outline-none"
              />
              {share?.has_password && (
                <label className="inline-flex items-center gap-1.5 mt-1.5 text-slate-400 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={clearPassword}
                    onChange={(e) => setClearPassword(e.target.checked)}
                  />
                  <span>{t('share.clearPassword')}</span>
                </label>
              )}
            </div>

            <div>
              <label className="block font-medium text-slate-600 dark:text-zinc-300 mb-1">
                {t('share.expiresLabel')}
              </label>
              <input
                type="date"
                value={expiresAt}
                onChange={(e) => setExpiresAt(e.target.value)}
                className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-transparent px-3 py-1.5 outline-none"
              />
            </div>
          </div>

          {error && (
            <div className="rounded-lg bg-rose-50 dark:bg-rose-950/40 text-rose-600 dark:text-rose-300 px-3 py-2 text-xs">
              {error}
            </div>
          )}

          <div className="flex items-center justify-between pt-2 border-t border-slate-100 dark:border-zinc-800">
            {share ? (
              <button
                type="button"
                disabled={revoking || saving}
                onClick={() => void handleRevoke()}
                className="inline-flex items-center gap-1 text-rose-600 hover:underline disabled:opacity-50"
              >
                <Trash2 className="w-3.5 h-3.5" />
                {revoking ? t('share.revoking') : t('share.revokeBtn')}
              </button>
            ) : (
              <span />
            )}
            <button
              type="button"
              disabled={saving || revoking}
              onClick={() => void handleSave()}
              className="px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium"
            >
              {saving ? t('common.saving') : share ? t('share.updateBtn') : t('share.createBtn')}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
