import React, { useMemo, useState } from 'react';
import { AlertCircle, Check, Plus, RefreshCw, Search, X } from 'lucide-react';
import { useI18n } from '@/lib/i18n';
import type { RemoteModelInfo } from '@/types';

interface ModelMultiSelectProps {
  selectedModels: string[];
  availableModels: RemoteModelInfo[];
  loading: boolean;
  fetchError: string | null;
  fetchInfo: string | null;
  onChange: (models: string[]) => void;
  onFetchModels: () => void;
}

export const ModelMultiSelect: React.FC<ModelMultiSelectProps> = ({
  selectedModels,
  availableModels,
  loading,
  fetchError,
  fetchInfo,
  onChange,
  onFetchModels,
}) => {
  const { t } = useI18n();
  const [query, setQuery] = useState('');

  const selectedSet = useMemo(() => new Set(selectedModels), [selectedModels]);

  const mergedOptions = useMemo(() => {
    const seen = new Set<string>();
    const dedupedAvail: RemoteModelInfo[] = [];
    for (const m of availableModels) {
      if (!m.id || seen.has(m.id)) continue;
      seen.add(m.id);
      dedupedAvail.push(m);
    }
    const customSelected: RemoteModelInfo[] = selectedModels
      .filter((id) => !seen.has(id))
      .map((id) => ({ id }));
    return [...customSelected, ...dedupedAvail];
  }, [availableModels, selectedModels]);

  const filteredOptions = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return mergedOptions;
    return mergedOptions.filter(
      (item) =>
        item.id.toLowerCase().includes(q) ||
        (item.display_name && item.display_name.toLowerCase().includes(q)) ||
        (item.owned_by && item.owned_by.toLowerCase().includes(q)),
    );
  }, [mergedOptions, query]);

  const parsedCustomTokens = useMemo(() => {
    if (!query.trim()) return [];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const part of query.split(/[,，]/g)) {
      const trimmed = part.trim();
      if (!trimmed || seen.has(trimmed)) continue;
      seen.add(trimmed);
      out.push(trimmed);
    }
    return out;
  }, [query]);

  const pendingCustomIds = useMemo(
    () => parsedCustomTokens.filter((id) => !selectedSet.has(id)),
    [parsedCustomTokens, selectedSet],
  );

  const allFilteredSelected =
    filteredOptions.length > 0 && filteredOptions.every((item) => selectedSet.has(item.id));

  const toggleModel = (modelId: string) => {
    if (selectedSet.has(modelId)) {
      onChange(selectedModels.filter((id) => id !== modelId));
    } else {
      onChange([...selectedModels, modelId]);
    }
  };

  const handleAddCustom = () => {
    if (pendingCustomIds.length === 0) return;
    onChange([...selectedModels, ...pendingCustomIds]);
    setQuery('');
  };

  const handleToggleSelectAllFiltered = () => {
    if (filteredOptions.length === 0) return;
    if (allFilteredSelected) {
      const filteredSet = new Set(filteredOptions.map((item) => item.id));
      onChange(selectedModels.filter((id) => !filteredSet.has(id)));
    } else {
      const additions = filteredOptions
        .map((item) => item.id)
        .filter((id) => !selectedSet.has(id));
      onChange([...selectedModels, ...additions]);
    }
  };

  return (
    <div className="space-y-2">
      {/* Top bar */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <label className="text-slate-500 font-medium">{t('modelSelect.label')}</label>
          <span className="px-1.5 py-0.5 rounded-md bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-200 text-[10px] font-medium">
            {t('modelSelect.selectedCount', { count: selectedModels.length })}
          </span>
          {availableModels.length > 0 && (
            <span className="text-[11px] text-slate-400">
              {t('modelSelect.availableCount', { count: availableModels.length })}
            </span>
          )}
        </div>
        <button
          type="button"
          disabled={loading}
          onClick={onFetchModels}
          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 hover:border-blue-400 hover:text-blue-600 dark:hover:text-blue-300 disabled:opacity-60 text-[11px] font-medium transition"
        >
          <RefreshCw className={`w-3 h-3 ${loading ? 'animate-spin' : ''}`} />
          {loading ? t('modelSelect.fetching') : t('modelSelect.fetchBtn')}
        </button>
      </div>

      {/* Status notices */}
      {fetchError && (
        <div className="flex items-start gap-1.5 rounded-lg bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-900/60 text-rose-700 dark:text-rose-200 px-2.5 py-1.5 text-[11px]">
          <AlertCircle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
          <span className="break-all">{fetchError}</span>
        </div>
      )}
      {fetchInfo && !fetchError && (
        <div className="rounded-lg bg-emerald-50 dark:bg-emerald-950/40 border border-emerald-200 dark:border-emerald-900/60 text-emerald-700 dark:text-emerald-200 px-2.5 py-1.5 text-[11px] break-all">
          {fetchInfo}
        </div>
      )}

      {/* Selected models strip */}
      {selectedModels.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 rounded-lg bg-slate-100/70 dark:bg-zinc-900/70 border border-slate-200/80 dark:border-zinc-800 px-2.5 py-2">
          {selectedModels.map((modelId) => (
            <span
              key={modelId}
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-blue-600 text-white text-[11px] font-mono max-w-[260px]"
              title={modelId}
            >
              <span className="truncate">{modelId}</span>
              <button
                type="button"
                onClick={() => toggleModel(modelId)}
                className="hover:bg-blue-700 rounded p-0.5 shrink-0"
                aria-label={t('modelSelect.removeAria', { id: modelId })}
              >
                <X className="w-2.5 h-2.5" />
              </button>
            </span>
          ))}
          <button
            type="button"
            onClick={() => onChange([])}
            className="ml-auto text-[11px] text-slate-400 hover:text-rose-500 px-1.5 py-0.5"
          >
            {t('modelSelect.clearSelected')}
          </button>
        </div>
      )}

      {/* Search & custom add bar */}
      <div className="flex items-center gap-2">
        <div className="relative flex-1 min-w-0">
          <Search className="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                e.preventDefault();
                handleAddCustom();
              } else if (e.key === 'Escape' && query) {
                e.preventDefault();
                setQuery('');
              }
            }}
            placeholder={t('modelSelect.searchPlaceholder')}
            className="w-full rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 pl-8 pr-3 py-1.5 text-xs focus:outline-none focus:border-blue-500"
          />
        </div>
        {pendingCustomIds.length > 0 && (
          <button
            type="button"
            onClick={handleAddCustom}
            className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-slate-900 dark:bg-zinc-100 text-white dark:text-zinc-900 text-[11px] font-medium shrink-0 hover:opacity-90"
          >
            <Plus className="w-3 h-3" />
            {t('common.add')}
          </button>
        )}
        {filteredOptions.length > 0 && (
          <button
            type="button"
            onClick={handleToggleSelectAllFiltered}
            className="px-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 hover:bg-slate-100 dark:hover:bg-zinc-800 text-[11px] text-slate-600 dark:text-zinc-300 shrink-0"
          >
            {allFilteredSelected ? t('modelSelect.deselectAll') : t('modelSelect.selectAll')}
          </button>
        )}
      </div>

      {/* Multi-row waterfall flow box */}
      <div className="flex flex-wrap gap-1.5 max-h-40 overflow-y-auto p-2.5 rounded-lg border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900">
        {filteredOptions.length === 0 ? (
          <div className="w-full py-3 text-center text-[11px] text-slate-400">
            {mergedOptions.length === 0
              ? t('modelSelect.emptyNoOptions')
              : t('modelSelect.emptyNoMatch')}
          </div>
        ) : (
          filteredOptions.map((item) => {
            const selected = selectedSet.has(item.id);
            const titleParts = [item.id];
            if (item.display_name) titleParts.push(item.display_name);
            if (item.owned_by) titleParts.push(`(${item.owned_by})`);
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => toggleModel(item.id)}
                title={titleParts.join(' · ')}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border text-[11px] transition max-w-full ${
                  selected
                    ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/60 text-blue-700 dark:text-blue-200 font-medium'
                    : 'border-slate-200 dark:border-zinc-700 bg-slate-50/60 dark:bg-zinc-800/50 text-slate-700 dark:text-zinc-300 hover:border-blue-300 dark:hover:border-blue-700'
                }`}
              >
                <span
                  className={`w-3.5 h-3.5 rounded flex items-center justify-center shrink-0 border ${
                    selected
                      ? 'bg-blue-600 border-blue-600 text-white'
                      : 'border-slate-300 dark:border-zinc-600 bg-white dark:bg-zinc-900'
                  }`}
                >
                  {selected && <Check className="w-2.5 h-2.5" />}
                </span>
                <span className="font-mono truncate max-w-[260px]">{item.id}</span>
              </button>
            );
          })
        )}
      </div>
    </div>
  );
};
