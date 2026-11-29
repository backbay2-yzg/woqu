import React, { useEffect, useRef, useState } from 'react';
import { Check, CheckCircle2, Pencil, RefreshCw, Sparkles, Trash2 } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import type { AIModelTarget, AIPromptTemplate, AIProvider, AIRouting } from '@/types';

interface AiRoutingPromptsTabProps {
  open: boolean;
  providers: AIProvider[];
  routing: AIRouting;
  setRouting: React.Dispatch<React.SetStateAction<AIRouting>>;
  showMsg: (text: string, isError?: boolean) => void;
}

export const AiRoutingPromptsTab: React.FC<AiRoutingPromptsTabProps> = ({
  open,
  providers,
  routing,
  setRouting,
  showMsg,
}) => {
  const { t } = useI18n();
  const promptTemplates = useAppStore((s) => s.promptTemplates);
  const loadPromptTemplates = useAppStore((s) => s.loadPromptTemplates);

  const [reindexing, setReindexing] = useState(false);
  const [routingNotice, setRoutingNotice] = useState<{ text: string; isError?: boolean } | null>(null);

  const [editingPromptId, setEditingPromptId] = useState<string | null>(null);
  const [ptIcon, setPtIcon] = useState('⚡');
  const [ptName, setPtName] = useState('');
  const [ptSys, setPtSys] = useState('');
  const [ptUser, setPtUser] = useState(() => t('settings.prompts.defaultUserTemplate'));
  const [savingPrompt, setSavingPrompt] = useState(false);
  const promptFormRef = useRef<HTMLDivElement>(null);

  const resetPromptForm = () => {
    setEditingPromptId(null);
    setPtIcon('⚡');
    setPtName('');
    setPtSys('');
    setPtUser(t('settings.prompts.defaultUserTemplate'));
  };

  useEffect(() => {
    if (!open) return;
    setRoutingNotice(null);
    resetPromptForm();
  }, [open]);

  const allModelChoices: Array<{ providerId: string; label: string; model: string }> = [];
  for (const p of providers) {
    if (!p.is_enabled) continue;
    for (const m of p.models) {
      allModelChoices.push({ providerId: p.id, label: `${p.name} / ${m}`, model: m });
    }
  }

  const encodeTarget = (target?: AIModelTarget | null) =>
    target ? `${target.provider_id}::${target.model}` : '';
  const decodeTarget = (v: string): AIModelTarget | null => {
    if (!v) return null;
    const [provider_id, ...rest] = v.split('::');
    return { provider_id, model: rest.join('::') };
  };

  const startEditPrompt = (pt: AIPromptTemplate) => {
    setEditingPromptId(pt.id);
    setPtIcon(pt.icon || '⚡');
    setPtName(pt.name);
    setPtSys(pt.system_prompt || '');
    setPtUser(pt.user_prompt_template || '');
    promptFormRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  };

  const handleSavePrompt = async () => {
    if (!ptName.trim() || !ptUser.trim()) {
      showMsg(t('settings.prompts.errRequired'), true);
      return;
    }
    setSavingPrompt(true);
    try {
      const oldId = editingPromptId;
      await api.createPromptTemplate({
        name: ptName.trim(),
        category: 'custom',
        icon: ptIcon.trim() || '⚡',
        system_prompt: ptSys.trim(),
        user_prompt_template: ptUser.trim(),
      });
      if (oldId) {
        await api.deletePromptTemplate(oldId);
      }
      resetPromptForm();
      await loadPromptTemplates();
      showMsg(oldId ? t('settings.prompts.updated') : t('settings.prompts.added'));
    } catch (err) {
      showMsg(
        err instanceof Error
          ? err.message
          : editingPromptId
            ? t('settings.prompts.errUpdate')
            : t('settings.prompts.errAdd'),
        true,
      );
    } finally {
      setSavingPrompt(false);
    }
  };

  return (
    <div className="space-y-6">
      {/* Task Routing */}
      <div className="rounded-xl border border-slate-200 dark:border-zinc-800 p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="font-semibold">{t('settings.routing.title')}</div>
          <button
            type="button"
            disabled={reindexing}
            onClick={async () => {
              setReindexing(true);
              setRoutingNotice(null);
              try {
                const r = await api.reindexSearch();
                const embedCount = r.vectors_indexed ?? 0;
                const text = r.message || t('settings.general.reindexDone', { count: embedCount });
                setRoutingNotice({ text });
                showMsg(text);
              } catch (err) {
                const text = err instanceof Error ? err.message : t('settings.general.reindexErr');
                setRoutingNotice({ text, isError: true });
                showMsg(text, true);
              } finally {
                setReindexing(false);
              }
            }}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800 disabled:opacity-60"
          >
            <RefreshCw className={`w-3 h-3 ${reindexing ? 'animate-spin' : ''}`} />
            {reindexing ? t('settings.general.reindexing') : t('settings.general.reindexBtn')}
          </button>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          {(
            [
              { key: 'chat', label: t('settings.routing.chat') },
              { key: 'writing', label: t('settings.routing.writing') },
              { key: 'summary', label: t('settings.routing.summary') },
              { key: 'autofill', label: t('settings.routing.autofill') },
              { key: 'embedding', label: t('settings.routing.embedding') },
            ] as const
          ).map((slot) => (
            <div key={slot.key}>
              <label className="block text-slate-500 mb-1">{slot.label}</label>
              <select
                value={encodeTarget(routing[slot.key])}
                onChange={(e) =>
                  setRouting((prev) => ({ ...prev, [slot.key]: decodeTarget(e.target.value) }))
                }
                className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-2.5 py-1.5"
              >
                <option value="">{t('settings.routing.autoFallback')}</option>
                {allModelChoices.map((c) => (
                  <option key={`${c.providerId}::${c.model}`} value={`${c.providerId}::${c.model}`}>
                    {c.label}
                  </option>
                ))}
              </select>
            </div>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <button
            type="button"
            onClick={async () => {
              setRoutingNotice(null);
              try {
                await api.saveRouting(routing);
                setRoutingNotice({ text: t('settings.routing.saved') });
                showMsg(t('settings.routing.saved'));
              } catch (err) {
                const text = err instanceof Error ? err.message : t('settings.routing.errSave');
                setRoutingNotice({ text, isError: true });
                showMsg(text, true);
              }
            }}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-slate-900 dark:bg-zinc-100 text-white dark:text-zinc-900 font-medium"
          >
            <CheckCircle2 className="w-3.5 h-3.5" />
            {t('settings.routing.saveBtn')}
          </button>
          {routingNotice && (
            <span
              className={`text-xs ${
                routingNotice.isError ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-600 dark:text-emerald-400'
              }`}
            >
              {routingNotice.text}
            </span>
          )}
        </div>
      </div>

      {/* Prompt templates */}
      <div className="space-y-2">
        <div className="font-semibold text-sm">
          {t('settings.prompts.title', { count: promptTemplates.length })}
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
          {promptTemplates.map((pt) => (
            <div
              key={pt.id}
              className={`rounded-xl border p-3 flex items-start justify-between gap-2 ${
                editingPromptId === pt.id
                  ? 'border-purple-400 bg-purple-50/40 dark:bg-purple-950/20'
                  : 'border-slate-200 dark:border-zinc-800'
              }`}
            >
              <div className="min-w-0">
                <div className="font-medium flex items-center gap-1.5">
                  <span>{pt.icon}</span>
                  <span className="truncate">{pt.name}</span>
                  {pt.is_builtin && (
                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 dark:bg-zinc-800 text-slate-400 shrink-0">
                      {t('settings.prompts.builtin')}
                    </span>
                  )}
                </div>
                <div className="text-[11px] text-slate-400 line-clamp-2 mt-1">
                  {pt.system_prompt || pt.user_prompt_template}
                </div>
              </div>
              {!pt.is_builtin && (
                <div className="flex items-center gap-1 shrink-0">
                  <button
                    type="button"
                    onClick={() => startEditPrompt(pt)}
                    title={t('common.edit')}
                    className="p-1 text-slate-400 hover:text-blue-600"
                  >
                    <Pencil className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      try {
                        await api.deletePromptTemplate(pt.id);
                        if (editingPromptId === pt.id) resetPromptForm();
                        await loadPromptTemplates();
                      } catch (err) {
                        showMsg(err instanceof Error ? err.message : t('settings.prompts.errDelete'), true);
                      }
                    }}
                    title={t('common.delete')}
                    className="p-1 text-slate-400 hover:text-rose-500"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      </div>

      {/* Add / Edit custom prompt */}
      <div
        ref={promptFormRef}
        className="rounded-xl border border-slate-200 dark:border-zinc-800 p-4 space-y-3 bg-slate-50/40 dark:bg-zinc-950/30"
      >
        <div className="flex items-center justify-between gap-2">
          <div className="font-semibold flex items-center gap-1.5">
            <Sparkles className="w-4 h-4 text-purple-600" />
            {editingPromptId ? t('settings.prompts.editTitle') : t('settings.prompts.addTitle')}
          </div>
          {editingPromptId && (
            <button
              type="button"
              onClick={resetPromptForm}
              className="px-2.5 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800 text-[11px]"
            >
              {t('settings.ai.cancelEdit')}
            </button>
          )}
        </div>
        <div className="flex gap-2">
          <input
            value={ptIcon}
            onChange={(e) => setPtIcon(e.target.value)}
            className="w-14 rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-2 py-1.5 text-center"
            aria-label={t('auth.icon')}
          />
          <input
            value={ptName}
            onChange={(e) => setPtName(e.target.value)}
            placeholder={t('settings.prompts.namePlaceholder')}
            className="flex-1 rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-3 py-1.5"
          />
        </div>
        <input
          value={ptSys}
          onChange={(e) => setPtSys(e.target.value)}
          placeholder={t('settings.prompts.sysPlaceholder')}
          className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-3 py-1.5"
        />
        <textarea
          rows={3}
          value={ptUser}
          onChange={(e) => setPtUser(e.target.value)}
          placeholder={t('settings.prompts.userPlaceholder')}
          className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 p-2.5"
        />
        <button
          type="button"
          disabled={savingPrompt}
          onClick={() => void handleSavePrompt()}
          className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-purple-600 hover:bg-purple-700 disabled:opacity-60 text-white font-medium"
        >
          {editingPromptId && <Check className="w-3.5 h-3.5" />}
          {savingPrompt
            ? t('common.saving')
            : editingPromptId
              ? t('settings.prompts.saveEditBtn')
              : t('settings.prompts.addBtn')}
        </button>
      </div>
    </div>
  );
};
