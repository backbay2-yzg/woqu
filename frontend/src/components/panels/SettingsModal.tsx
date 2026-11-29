import React, { useEffect, useState } from 'react';
import { Bot, KeyRound, Palette, Settings, Wand2, X } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import type { AIModelTarget, AIProvider, AIRouting } from '@/types';
import { AiProvidersTab } from './settings/AiProvidersTab';
import { AiRoutingPromptsTab } from './settings/AiRoutingPromptsTab';
import { GeneralTab } from './settings/GeneralTab';
import { SecurityTab } from './settings/SecurityTab';

interface SettingsModalProps {
  open: boolean;
  onClose: () => void;
}

type SettingsTab = 'ai_providers' | 'ai_routing_prompts' | 'general' | 'security';

function sanitizeRouting(rt: AIRouting, provList: AIProvider[]): AIRouting {
  const validKeys = new Set<string>();
  for (const p of provList) {
    if (!p.is_enabled) continue;
    for (const m of p.models) {
      validKeys.add(`${p.id}::${m}`);
    }
  }
  const check = (target?: AIModelTarget | null): AIModelTarget | null => {
    if (!target || !target.provider_id || !target.model) return null;
    return validKeys.has(`${target.provider_id}::${target.model}`) ? target : null;
  };
  return {
    chat: check(rt.chat),
    writing: check(rt.writing),
    summary: check(rt.summary),
    autofill: check(rt.autofill),
    embedding: check(rt.embedding),
  };
}

export const SettingsModal: React.FC<SettingsModalProps> = ({ open, onClose }) => {
  const { t } = useI18n();
  const [tab, setTab] = useState<SettingsTab>('ai_providers');
  const [providers, setProviders] = useState<AIProvider[]>([]);
  const [routing, setRouting] = useState<AIRouting>({});
  const [msg, setMsg] = useState<string | null>(null);
  const [msgError, setMsgError] = useState(false);

  const showMsg = (text: string, isError = false) => {
    setMsg(text);
    setMsgError(isError);
  };

  const loadAI = async () => {
    try {
      const [provs, rt] = await Promise.all([api.listProviders(), api.getRouting()]);
      setProviders(provs);
      setRouting(sanitizeRouting(rt || {}, provs));
    } catch (err) {
      showMsg(err instanceof Error ? err.message : t('settings.ai.errLoad'), true);
    }
  };

  useEffect(() => {
    if (!open) return;
    setMsg(null);
    setMsgError(false);
    void loadAI();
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

  const navItems: Array<{ id: SettingsTab; label: string; icon: React.ReactNode }> = [
    { id: 'ai_providers', label: t('settings.tab.aiProviders'), icon: <Bot className="w-4 h-4" /> },
    { id: 'ai_routing_prompts', label: t('settings.tab.aiRoutingPrompts'), icon: <Wand2 className="w-4 h-4" /> },
    { id: 'general', label: t('settings.tab.general'), icon: <Palette className="w-4 h-4" /> },
    { id: 'security', label: t('settings.tab.security'), icon: <KeyRound className="w-4 h-4" /> },
  ];

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('settings.title')}
      onClick={onClose}
      className="fixed inset-0 z-50 bg-black/45 backdrop-blur-xs flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-4xl h-[85vh] rounded-2xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl flex flex-col overflow-hidden"
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-zinc-800">
          <div className="flex items-center gap-2 text-sm font-semibold">
            <Settings className="w-4 h-4 text-blue-600" />
            <span>{t('settings.title')}</span>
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
          {/* Navigation */}
          <div className="md:col-span-3 border-b md:border-b-0 md:border-r border-slate-200 dark:border-zinc-800 p-3 flex md:flex-col gap-1 overflow-x-auto bg-slate-50/50 dark:bg-zinc-950/30 text-xs shrink-0">
            {navItems.map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => {
                  setTab(item.id);
                  setMsg(null);
                  setMsgError(false);
                }}
                className={`shrink-0 md:w-full flex items-center gap-2.5 px-3 py-2 rounded-xl font-medium transition ${
                  tab === item.id
                    ? 'bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-200'
                    : 'text-slate-600 dark:text-zinc-300 hover:bg-slate-100 dark:hover:bg-zinc-800'
                }`}
              >
                {item.icon}
                <span>{item.label}</span>
              </button>
            ))}
          </div>

          {/* Active Tab Content */}
          <div className="md:col-span-9 p-6 overflow-y-auto space-y-6 text-xs">
            {msg && (
              <div
                className={`rounded-xl px-3.5 py-2.5 ${
                  msgError
                    ? 'bg-rose-50 dark:bg-rose-950/40 text-rose-700 dark:text-rose-200 border border-rose-200 dark:border-rose-900/60'
                    : 'bg-blue-50 dark:bg-blue-950/40 text-blue-700 dark:text-blue-200'
                }`}
              >
                {msg}
              </div>
            )}

            {tab === 'ai_providers' && (
              <AiProvidersTab open={open} providers={providers} onReloadAI={loadAI} showMsg={showMsg} />
            )}
            {tab === 'ai_routing_prompts' && (
              <AiRoutingPromptsTab
                open={open}
                providers={providers}
                routing={routing}
                setRouting={setRouting}
                showMsg={showMsg}
              />
            )}
            {tab === 'general' && <GeneralTab open={open} showMsg={showMsg} />}
            {tab === 'security' && <SecurityTab open={open} onCloseModal={onClose} showMsg={showMsg} />}
          </div>
        </div>
      </div>
    </div>
  );
};
