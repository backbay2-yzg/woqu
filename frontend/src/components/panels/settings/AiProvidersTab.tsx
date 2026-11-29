import React, { useEffect, useRef, useState } from 'react';
import { AlertCircle, Check, CheckCircle2, Pencil, Plus, Trash2 } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import type { AIProvider, RemoteModelInfo } from '@/types';
import { ModelMultiSelect } from '../ModelMultiSelect';

const EMBEDDING_MODEL_RE = /(embed|bge-|bge\/|nomic-embed|m3e|gte-)/i;

function pickTestModel(models: string[]): string | undefined {
  return models.find((m) => !EMBEDDING_MODEL_RE.test(m)) || models[0];
}

const PRESETS = [
  {
    name: 'DeepSeek',
    type: 'openai_compatible',
    url: 'https://api.deepseek.com/v1',
    models: ['deepseek-chat', 'deepseek-reasoner'],
  },
  {
    name: 'OpenAI',
    type: 'openai_compatible',
    url: 'https://api.openai.com/v1',
    models: ['gpt-4o-mini', 'gpt-4o', 'text-embedding-3-small'],
  },
  {
    name: '通义千问 (DashScope)',
    type: 'openai_compatible',
    url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    models: ['qwen-plus', 'qwen-max', 'text-embedding-v3'],
  },
  {
    name: '硅基流动 SiliconFlow',
    type: 'openai_compatible',
    url: 'https://api.siliconflow.cn/v1',
    models: ['Qwen/Qwen2.5-72B-Instruct', 'BAAI/bge-m3'],
  },
  {
    name: '本地 Ollama',
    type: 'openai_compatible',
    url: 'http://localhost:11434/v1',
    models: ['qwen2.5:7b', 'nomic-embed-text'],
  },
  {
    name: 'Anthropic Claude',
    type: 'anthropic',
    url: 'https://api.anthropic.com',
    models: ['claude-3-7-sonnet-latest', 'claude-3-5-haiku-latest'],
  },
  {
    name: 'Google Gemini',
    type: 'gemini',
    url: 'https://generativelanguage.googleapis.com',
    models: ['gemini-2.5-flash', 'gemini-2.5-pro', 'text-embedding-004'],
  },
] as const;

interface AiProvidersTabProps {
  open: boolean;
  providers: AIProvider[];
  onReloadAI: () => Promise<void>;
  showMsg: (text: string, isError?: boolean) => void;
}

export const AiProvidersTab: React.FC<AiProvidersTabProps> = ({
  open,
  providers,
  onReloadAI,
  showMsg,
}) => {
  const { t } = useI18n();

  const [pName, setPName] = useState('');
  const [pType, setPType] = useState<'openai_compatible' | 'anthropic' | 'gemini'>('openai_compatible');
  const [pUrl, setPUrl] = useState('https://api.openai.com/v1');
  const [pKey, setPKey] = useState('');
  const [selectedModels, setSelectedModels] = useState<string[]>([]);
  const [availableModels, setAvailableModels] = useState<RemoteModelInfo[]>([]);
  const [modelsUntouchedFromPreset, setModelsUntouchedFromPreset] = useState(false);
  const [fetchingModels, setFetchingModels] = useState(false);
  const [fetchModelsError, setFetchModelsError] = useState<string | null>(null);
  const [fetchModelsInfo, setFetchModelsInfo] = useState<string | null>(null);
  const [savingProvider, setSavingProvider] = useState(false);
  const [providerError, setProviderError] = useState<string | null>(null);
  const [providerSuccess, setProviderSuccess] = useState<string | null>(null);
  const [editingProviderId, setEditingProviderId] = useState<string | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [testResult, setTestResult] = useState<string | null>(null);

  const providerFormRef = useRef<HTMLDivElement>(null);
  const fetchSeqRef = useRef(0);

  const resetProviderForm = () => {
    fetchSeqRef.current++;
    setEditingProviderId(null);
    setPName('');
    setPType('openai_compatible');
    setPUrl('https://api.openai.com/v1');
    setPKey('');
    setSelectedModels([]);
    setAvailableModels([]);
    setModelsUntouchedFromPreset(false);
    setFetchingModels(false);
    setFetchModelsError(null);
    setFetchModelsInfo(null);
    setProviderError(null);
    setProviderSuccess(null);
  };

  useEffect(() => {
    if (!open) return;
    setTestResult(null);
    resetProviderForm();
  }, [open]);

  const handleFetchModels = async () => {
    setFetchModelsError(null);
    setFetchModelsInfo(null);
    setProviderError(null);

    if (!pUrl.trim()) {
      setFetchModelsError(t('settings.ai.errBaseUrlBeforeFetch'));
      return;
    }

    const seq = ++fetchSeqRef.current;
    setFetchingModels(true);
    try {
      const res = await api.fetchProviderModels({
        provider_id: editingProviderId || undefined,
        provider_type: pType,
        base_url: pUrl.trim(),
        api_key: pKey.trim(),
      });
      if (seq !== fetchSeqRef.current) return;
      const items = res.items && res.items.length > 0 ? res.items : res.models.map((id) => ({ id }));
      setAvailableModels(items);

      if (res.models.length === 0) {
        setFetchModelsInfo(t('settings.ai.fetchEmpty', { endpoint: res.endpoint }));
      } else {
        setFetchModelsInfo(t('settings.ai.fetchFound', { endpoint: res.endpoint, count: res.models.length }));
      }

      if (modelsUntouchedFromPreset) {
        const remoteSet = new Set(res.models);
        const matched = selectedModels.filter((m) => remoteSet.has(m));
        if (matched.length > 0) {
          setSelectedModels(matched);
        } else if (res.models.length === 1) {
          setSelectedModels([res.models[0]]);
        } else {
          setSelectedModels([]);
        }
        setModelsUntouchedFromPreset(false);
      }
    } catch (err) {
      if (seq !== fetchSeqRef.current) return;
      setFetchModelsError(err instanceof Error ? err.message : t('settings.ai.fetchFailed'));
    } finally {
      if (seq === fetchSeqRef.current) {
        setFetchingModels(false);
      }
    }
  };

  const handleSaveProvider = async () => {
    setProviderError(null);
    setProviderSuccess(null);

    if (!pName.trim()) {
      setProviderError(t('settings.ai.errName'));
      return;
    }
    if (!pUrl.trim()) {
      setProviderError(t('settings.ai.errUrl'));
      return;
    }
    if (selectedModels.length === 0) {
      setProviderError(t('settings.ai.errModels'));
      return;
    }

    setSavingProvider(true);
    try {
      if (editingProviderId) {
        const payload: Record<string, unknown> = {
          name: pName.trim(),
          provider_type: pType,
          base_url: pUrl.trim(),
          models: selectedModels,
        };
        if (pKey.trim() !== '') {
          payload.api_key = pKey.trim();
        }
        await api.updateProvider(editingProviderId, payload);
        resetProviderForm();
        await onReloadAI();
        setProviderSuccess(t('settings.ai.providerUpdated'));
        showMsg(t('settings.ai.providerUpdated'));
      } else {
        await api.createProvider({
          name: pName.trim(),
          provider_type: pType,
          base_url: pUrl.trim(),
          api_key: pKey.trim(),
          models: selectedModels,
        });
        resetProviderForm();
        await onReloadAI();
        setProviderSuccess(t('settings.ai.providerCreated'));
        showMsg(t('settings.ai.providerCreated'));
      }
    } catch (err) {
      setProviderError(err instanceof Error ? err.message : t('settings.ai.errSave'));
    } finally {
      setSavingProvider(false);
    }
  };

  return (
    <div className="space-y-6">
      {/* Existing providers */}
      <div className="space-y-2.5">
        <div className="font-semibold text-sm">
          {t('settings.ai.configuredProviders', { count: providers.length })}
        </div>
        {providers.length === 0 ? (
          <div className="rounded-xl border border-dashed border-slate-200 dark:border-zinc-700 p-4 text-slate-400">
            {t('settings.ai.noProviders')}
          </div>
        ) : (
          providers.map((p) => (
            <div
              key={p.id}
              className="rounded-xl border border-slate-200 dark:border-zinc-800 p-3.5 flex flex-wrap items-start justify-between gap-3"
            >
              <div className="space-y-1 min-w-0 flex-1">
                <div className="font-semibold flex flex-wrap items-center gap-2">
                  <span>{p.name}</span>
                  <span className="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-zinc-800 text-[10px] font-normal">
                    {p.provider_type}
                  </span>
                  {p.has_api_key && (
                    <span className="text-[10px] font-mono text-emerald-600">{p.api_key_masked}</span>
                  )}
                </div>
                <div className="text-[11px] text-slate-400 truncate">{p.base_url}</div>
                {p.models.length > 0 && (
                  <div className="flex flex-wrap gap-1 mt-1">
                    {p.models.map((m) => (
                      <span
                        key={m}
                        className="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-zinc-800 text-slate-600 dark:text-zinc-300 text-[10px] font-mono"
                      >
                        {m}
                      </span>
                    ))}
                  </div>
                )}
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                <label
                  className="inline-flex items-center gap-1 px-2 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 cursor-pointer select-none"
                  title={p.is_enabled ? t('settings.ai.enabledTitle') : t('settings.ai.disabledTitle')}
                >
                  <input
                    type="checkbox"
                    checked={p.is_enabled}
                    onChange={async () => {
                      try {
                        await api.updateProvider(p.id, { is_enabled: !p.is_enabled });
                        await onReloadAI();
                      } catch (err) {
                        showMsg(err instanceof Error ? err.message : t('settings.ai.errToggle'), true);
                      }
                    }}
                    aria-label={t('settings.ai.toggleAria', { name: p.name })}
                  />
                  <span className="text-[11px] text-slate-500 dark:text-zinc-400">
                    {p.is_enabled ? t('settings.ai.enabled') : t('settings.ai.disabled')}
                  </span>
                </label>
                <button
                  type="button"
                  onClick={() => {
                    fetchSeqRef.current++;
                    setFetchingModels(false);
                    setEditingProviderId(p.id);
                    setPName(p.name);
                    setPType(p.provider_type);
                    setPUrl(p.base_url);
                    setPKey('');
                    setSelectedModels([...p.models]);
                    setAvailableModels(p.models.map((id) => ({ id })));
                    setModelsUntouchedFromPreset(false);
                    setFetchModelsError(null);
                    setFetchModelsInfo(null);
                    setProviderError(null);
                    setProviderSuccess(null);
                    providerFormRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
                  }}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800"
                >
                  <Pencil className="w-3 h-3" />
                  {t('common.edit')}
                </button>
                <button
                  type="button"
                  disabled={testingId === p.id}
                  onClick={async () => {
                    const modelToTest = pickTestModel(p.models);
                    if (!modelToTest) {
                      setTestResult(t('settings.ai.testNoModel', { name: p.name }));
                      return;
                    }
                    setTestingId(p.id);
                    setTestResult(null);
                    try {
                      const r = await api.testProvider(p.id, modelToTest);
                      setTestResult(
                        t('settings.ai.testSuccess', {
                          name: p.name,
                          model: modelToTest,
                          ms: r.latency_ms,
                          reply: r.reply,
                        }),
                      );
                    } catch (err) {
                      setTestResult(
                        t('settings.ai.testFailed', {
                          name: p.name,
                          err: err instanceof Error ? err.message : 'Error',
                        }),
                      );
                    } finally {
                      setTestingId(null);
                    }
                  }}
                  className="px-2.5 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800 disabled:opacity-60"
                >
                  {testingId === p.id ? t('settings.ai.testing') : t('settings.ai.testConnection')}
                </button>
                <button
                  type="button"
                  onClick={async () => {
                    try {
                      await api.deleteProvider(p.id);
                      if (editingProviderId === p.id) {
                        resetProviderForm();
                      }
                      await onReloadAI();
                    } catch (err) {
                      setTestResult(
                        t('settings.ai.deleteFailed', {
                          err: err instanceof Error ? err.message : 'Error',
                        }),
                      );
                    }
                  }}
                  className="p-1.5 text-slate-400 hover:text-rose-500"
                  aria-label={t('settings.ai.deleteAria', { name: p.name })}
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          ))
        )}
        {testResult && (
          <div className="rounded-xl bg-slate-100 dark:bg-zinc-800 px-3 py-2 text-xs">{testResult}</div>
        )}
      </div>

      {/* Add / Edit provider */}
      <div
        ref={providerFormRef}
        className="rounded-xl border border-slate-200 dark:border-zinc-800 p-4 space-y-3 bg-slate-50/40 dark:bg-zinc-950/30"
      >
        <div className="flex items-center justify-between gap-2">
          <div className="font-semibold">
            {editingProviderId ? t('settings.ai.editProviderTitle') : t('settings.ai.addProviderTitle')}
          </div>
          {editingProviderId && (
            <button
              type="button"
              onClick={resetProviderForm}
              className="px-2.5 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800 text-[11px]"
            >
              {t('settings.ai.cancelEdit')}
            </button>
          )}
        </div>
        <div className="flex flex-wrap gap-1.5">
          {PRESETS.map((pre) => (
            <button
              key={pre.name}
              type="button"
              onClick={() => {
                fetchSeqRef.current++;
                setFetchingModels(false);
                if (editingProviderId) {
                  setEditingProviderId(null);
                  setPKey('');
                }
                setPName(pre.name);
                setPType(pre.type);
                setPUrl(pre.url);
                setSelectedModels([...pre.models]);
                setAvailableModels(pre.models.map((id) => ({ id })));
                setModelsUntouchedFromPreset(true);
                setFetchModelsError(null);
                setFetchModelsInfo(null);
                setProviderError(null);
                setProviderSuccess(null);
              }}
              className="px-2.5 py-1 rounded-full border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 hover:border-blue-400 text-[11px]"
            >
              + {pre.name}
            </button>
          ))}
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label className="block text-slate-500 mb-1">{t('settings.ai.displayName')}</label>
            <input
              value={pName}
              onChange={(e) => {
                setPName(e.target.value);
                setProviderError(null);
              }}
              placeholder={t('settings.ai.displayNamePlaceholder')}
              className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-3 py-1.5"
            />
          </div>
          <div>
            <label className="block text-slate-500 mb-1">{t('settings.ai.protocolType')}</label>
            <select
              value={pType}
              onChange={(e) => {
                const nextType = e.target.value as 'openai_compatible' | 'anthropic' | 'gemini';
                const defaultUrls = [
                  '',
                  'https://api.openai.com/v1',
                  'https://api.anthropic.com',
                  'https://generativelanguage.googleapis.com',
                ];
                if (defaultUrls.includes(pUrl.trim())) {
                  setPUrl(
                    nextType === 'anthropic'
                      ? 'https://api.anthropic.com'
                      : nextType === 'gemini'
                        ? 'https://generativelanguage.googleapis.com'
                        : 'https://api.openai.com/v1',
                  );
                }
                setPType(nextType);
                setFetchModelsError(null);
                setFetchModelsInfo(null);
                setProviderError(null);
              }}
              className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-3 py-1.5"
            >
              <option value="openai_compatible">{t('settings.ai.protoOpenai')}</option>
              <option value="anthropic">{t('settings.ai.protoAnthropic')}</option>
              <option value="gemini">{t('settings.ai.protoGemini')}</option>
            </select>
          </div>
          <div>
            <label className="block text-slate-500 mb-1">{t('settings.ai.baseUrl')}</label>
            <input
              value={pUrl}
              onChange={(e) => {
                setPUrl(e.target.value);
                setProviderError(null);
              }}
              className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-3 py-1.5"
            />
          </div>
          <div>
            <label className="block text-slate-500 mb-1">{t('settings.ai.apiKeyLabel')}</label>
            <input
              type="password"
              value={pKey}
              onChange={(e) => setPKey(e.target.value)}
              placeholder={editingProviderId ? t('settings.ai.apiKeyEditPlaceholder') : 'sk-...'}
              className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 px-3 py-1.5"
            />
          </div>
        </div>

        <ModelMultiSelect
          selectedModels={selectedModels}
          availableModels={availableModels}
          loading={fetchingModels}
          fetchError={fetchModelsError}
          fetchInfo={fetchModelsInfo}
          onChange={(models) => {
            setSelectedModels(models);
            setModelsUntouchedFromPreset(false);
            setProviderError(null);
          }}
          onFetchModels={handleFetchModels}
        />

        {providerError && (
          <div className="flex items-start gap-1.5 rounded-lg bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-900/60 text-rose-700 dark:text-rose-200 px-3 py-2 text-xs">
            <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
            <span className="break-all">{providerError}</span>
          </div>
        )}
        {providerSuccess && (
          <div className="flex items-start gap-1.5 rounded-lg bg-emerald-50 dark:bg-emerald-950/40 border border-emerald-200 dark:border-emerald-900/60 text-emerald-700 dark:text-emerald-200 px-3 py-2 text-xs">
            <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5" />
            <span>{providerSuccess}</span>
          </div>
        )}

        <button
          type="button"
          disabled={savingProvider}
          onClick={() => void handleSaveProvider()}
          className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-60 text-white font-medium"
        >
          {editingProviderId ? <Check className="w-3.5 h-3.5" /> : <Plus className="w-3.5 h-3.5" />}
          {savingProvider
            ? t('common.saving')
            : editingProviderId
              ? t('settings.ai.saveChanges')
              : t('settings.ai.saveProvider')}
        </button>
      </div>
    </div>
  );
};
