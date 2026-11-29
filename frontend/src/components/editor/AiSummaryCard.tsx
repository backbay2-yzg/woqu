import React, { useEffect, useRef, useState } from 'react';
import { Check, ChevronDown, ChevronRight, PlusCircle, RefreshCw, Sparkles, Square } from 'lucide-react';
import { MarkdownView } from '@/components/common/MarkdownView';
import { streamSSE } from '@/lib/api';

interface AiSummaryCardProps {
  pageId: string;
  initialSummary: string;
  readonly?: boolean;
  triggerKey?: number;
  onSavedSummary: (summary: string) => void;
  onInsertCallout?: (summaryText: string) => void | Promise<void>;
}

export const AiSummaryCard: React.FC<AiSummaryCardProps> = ({
  pageId,
  initialSummary,
  readonly,
  triggerKey,
  onSavedSummary,
  onInsertCallout,
}) => {
  const cardRef = useRef<HTMLDivElement | null>(null);
  const lastTriggerRef = useRef<number>(triggerKey ?? 0);
  const abortRef = useRef<AbortController | null>(null);
  const insertedTimerRef = useRef<number | null>(null);

  const [summary, setSummary] = useState(initialSummary);
  const [thinkingText, setThinkingText] = useState('');
  const [expanded, setExpanded] = useState(Boolean(initialSummary));
  const [generating, setGenerating] = useState(false);
  const [elapsedSec, setElapsedSec] = useState(0);
  const [inserting, setInserting] = useState(false);
  const [inserted, setInserted] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    abortRef.current?.abort();
    abortRef.current = null;
    setGenerating(false);
    setSummary(initialSummary);
    setThinkingText('');
    setError(null);
    setInserted(false);
    setExpanded(Boolean(initialSummary));
  }, [pageId]);

  useEffect(() => {
    if (!generating) {
      setSummary(initialSummary);
      if (initialSummary) setExpanded(true);
    }
  }, [initialSummary]);

  useEffect(() => {
    if (!generating) {
      setElapsedSec(0);
      return;
    }
    const startedAt = Date.now();
    const timer = window.setInterval(() => {
      setElapsedSec(Math.floor((Date.now() - startedAt) / 1000));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [generating]);

  useEffect(() => {
    return () => {
      abortRef.current?.abort();
      if (insertedTimerRef.current !== null) window.clearTimeout(insertedTimerRef.current);
    };
  }, []);

  const handleStop = () => {
    abortRef.current?.abort();
    abortRef.current = null;
    setGenerating(false);
    setThinkingText('');
  };

  const handleGenerate = async () => {
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;

    setExpanded(true);
    setGenerating(true);
    setError(null);
    setInserted(false);
    setThinkingText('');
    setSummary('');

    let acc = '';
    let gotDone = false;
    let gotErr = false;

    try {
      await streamSSE(
        '/api/v1/ai/summarize',
        { page_id: pageId, save: true },
        {
          signal: ctrl.signal,
          onEvent: (evt, data) => {
            if (evt === 'thinking' && data && typeof data === 'object' && 'text' in data) {
              setThinkingText((prev) => prev + String((data as { text: string }).text));
            } else if (evt === 'delta' && data && typeof data === 'object' && 'text' in data) {
              acc += String((data as { text: string }).text);
              setSummary(acc);
            } else if (evt === 'done' && data && typeof data === 'object' && 'summary' in data) {
              gotDone = true;
              const fin = String((data as { summary: string }).summary);
              setSummary(fin);
              onSavedSummary(fin);
            } else if (evt === 'error' && data && typeof data === 'object' && 'error' in data) {
              gotErr = true;
              setError(String((data as { error: string }).error));
            }
          },
        },
      );
      if (abortRef.current === ctrl && !ctrl.signal.aborted && !gotDone && !gotErr && !acc) {
        setError('模型未返回有效摘要内容，请检查模型配置后重试');
      }
    } catch (err) {
      if ((err as Error).name === 'AbortError' || ctrl.signal.aborted || abortRef.current !== ctrl) return;
      setError(err instanceof Error ? err.message : '生成摘要失败');
    } finally {
      if (abortRef.current === ctrl && !ctrl.signal.aborted) {
        setGenerating(false);
        setThinkingText('');
      }
    }
  };

  useEffect(() => {
    if (triggerKey && triggerKey !== lastTriggerRef.current) {
      lastTriggerRef.current = triggerKey;
      cardRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
      void handleGenerate();
    }
  }, [triggerKey]);

  const handleInsert = async () => {
    if (!summary || !onInsertCallout || inserting) return;
    setInserting(true);
    setError(null);
    try {
      await onInsertCallout(summary);
      setInserted(true);
      if (insertedTimerRef.current !== null) window.clearTimeout(insertedTimerRef.current);
      insertedTimerRef.current = window.setTimeout(() => {
        insertedTimerRef.current = null;
        setInserted(false);
      }, 2000);
    } catch (err) {
      setError(err instanceof Error ? err.message : '插入正文失败');
    } finally {
      setInserting(false);
    }
  };

  if (readonly && !summary) return null;

  return (
    <div
      ref={cardRef}
      className="my-4 rounded-xl border border-indigo-200/80 dark:border-indigo-900/60 bg-gradient-to-br from-indigo-50/70 via-purple-50/40 to-white dark:from-indigo-950/30 dark:via-purple-950/20 dark:to-zinc-900/40 overflow-hidden"
    >
      <div className="flex items-center justify-between px-4 py-2.5">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex items-center gap-2 text-xs font-semibold text-indigo-700 dark:text-indigo-300"
        >
          {expanded ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
          <Sparkles className={`w-3.5 h-3.5 ${generating ? 'animate-pulse' : ''}`} />
          <span>AI 文档摘要与待办提炼</span>
        </button>

        {!readonly && (
          <div className="flex items-center gap-2">
            {summary && onInsertCallout && !generating && (
              <button
                type="button"
                disabled={inserting}
                onClick={() => void handleInsert()}
                className="no-print inline-flex items-center gap-1 px-2 py-1 rounded-lg text-[11px] font-medium text-indigo-700 dark:text-indigo-300 hover:bg-indigo-100/70 dark:hover:bg-indigo-900/40 disabled:opacity-50 transition"
              >
                {inserted ? <Check className="w-3 h-3 text-emerald-600" /> : <PlusCircle className="w-3 h-3" />}
                {inserting ? '插入中...' : inserted ? '已插入正文' : '插入正文'}
              </button>
            )}
            {generating ? (
              <button
                type="button"
                onClick={handleStop}
                className="no-print inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-rose-600 hover:bg-rose-700 text-white text-[11px] font-medium transition"
              >
                <Square className="w-3 h-3 fill-current" />
                停止 ({elapsedSec}s)
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void handleGenerate()}
                className="no-print inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-[11px] font-medium transition"
              >
                <RefreshCw className="w-3 h-3" />
                {summary ? '重新生成' : '一键生成摘要'}
              </button>
            )}
          </div>
        )}
      </div>

      {expanded && (summary || error || generating) && (
        <div className="px-4 pb-3.5 pt-2 border-t border-indigo-100/80 dark:border-indigo-900/40">
          {error ? (
            <div className="text-xs text-rose-600 dark:text-rose-400">{error}</div>
          ) : generating && !summary ? (
            <div className="space-y-1.5 text-xs text-indigo-700 dark:text-indigo-300">
              <div className="flex items-center gap-2 animate-pulse">
                <RefreshCw className="w-3.5 h-3.5 animate-spin" />
                <span>
                  {thinkingText ? '模型正在深度思考...' : '正在阅读文档并提炼要点...'} ({elapsedSec}s)
                </span>
              </div>
              {thinkingText && (
                <div className="rounded-lg bg-white/70 dark:bg-zinc-900/50 border border-indigo-100 dark:border-indigo-900/40 px-2.5 py-1.5 text-[11px] text-slate-500 dark:text-zinc-400 max-h-24 overflow-y-auto whitespace-pre-wrap">
                  {thinkingText}
                </div>
              )}
            </div>
          ) : (
            <MarkdownView content={summary} size="sm" />
          )}
        </div>
      )}
    </div>
  );
};
