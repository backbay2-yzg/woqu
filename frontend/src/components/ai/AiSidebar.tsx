import React, { useEffect, useRef, useState } from 'react';
import {
  AlertCircle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FileText,
  History,
  Loader2,
  MessageSquarePlus,
  Send,
  Sparkles,
  Square,
  Trash2,
  X,
  XCircle,
} from 'lucide-react';
import { MarkdownView } from '@/components/common/MarkdownView';
import { api, streamSSE } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import type { AIConversation, AIMessage, Citation, PendingAction } from '@/types';

interface AiSidebarProps {
  onClose: () => void;
  onNavigatePage: (pageId: string) => void;
}

export const AiSidebar: React.FC<AiSidebarProps> = ({ onClose, onNavigatePage }) => {
  const { t } = useI18n();
  const activePage = useAppStore((s) => s.activePage);
  const refreshActivePage = useAppStore((s) => s.refreshActivePage);
  const loadTree = useAppStore((s) => s.loadTree);
  const flushPendingSave = useAppStore((s) => s.flushPendingSave);

  const [conversations, setConversations] = useState<AIConversation[]>([]);
  const [activeConvId, setActiveConvId] = useState<string>('');
  const [messages, setMessages] = useState<AIMessage[]>([]);
  const [scopeType, setScopeType] = useState<'current_page' | 'folder' | 'all'>('all');
  const [input, setInput] = useState('');
  const [streaming, setStreaming] = useState(false);
  const [elapsedSec, setElapsedSec] = useState(0);
  const [liveAssistantText, setLiveAssistantText] = useState('');
  const [liveThinking, setLiveThinking] = useState('');
  const [showThinking, setShowThinking] = useState(false);
  const [liveCitations, setLiveCitations] = useState<Citation[]>([]);
  const [liveActions, setLiveActions] = useState<PendingAction[]>([]);
  const [toolStatus, setToolStatus] = useState<string>('');
  const [busyActionId, setBusyActionId] = useState<string | null>(null);
  const [sidebarError, setSidebarError] = useState<string | null>(null);
  const [showConvList, setShowConvList] = useState(false);

  const bottomRef = useRef<HTMLDivElement | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const liveAccRef = useRef<string>('');
  const liveCitationsRef = useRef<Citation[]>([]);
  const activeConvIdRef = useRef<string>('');
  activeConvIdRef.current = activeConvId;
  const convReqSeqRef = useRef(0);

  const resetLiveStream = () => {
    setStreaming(false);
    setToolStatus('');
    setLiveAssistantText('');
    setLiveThinking('');
    setShowThinking(false);
    setLiveCitations([]);
    setLiveActions([]);
    liveAccRef.current = '';
    liveCitationsRef.current = [];
  };

  useEffect(() => {
    void loadConversations();
    return () => abortRef.current?.abort();
  }, []);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages, liveAssistantText, liveThinking, liveActions, streaming]);

  useEffect(() => {
    if (!streaming) {
      setElapsedSec(0);
      return;
    }
    const startedAt = Date.now();
    const timer = window.setInterval(() => {
      setElapsedSec(Math.floor((Date.now() - startedAt) / 1000));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [streaming]);

  const loadConversations = async () => {
    const seq = ++convReqSeqRef.current;
    try {
      const list = await api.listConversations();
      if (seq !== convReqSeqRef.current) return;
      setConversations(list);
      if (list.length > 0) {
        setActiveConvId(list[0].id);
        activeConvIdRef.current = list[0].id;
        const msgs = await api.listMessages(list[0].id);
        if (seq !== convReqSeqRef.current || activeConvIdRef.current !== list[0].id) return;
        setMessages(msgs);
      }
    } catch (err) {
      if (seq !== convReqSeqRef.current) return;
      setSidebarError(err instanceof Error ? err.message : t('ai.errLoadConvs'));
    }
  };

  const handleSelectConv = async (id: string, closeDrawer = true) => {
    abortRef.current?.abort();
    abortRef.current = null;
    resetLiveStream();
    setSidebarError(null);
    setActiveConvId(id);
    activeConvIdRef.current = id;
    if (closeDrawer) setShowConvList(false);
    const seq = ++convReqSeqRef.current;
    try {
      const msgs = await api.listMessages(id);
      if (seq !== convReqSeqRef.current || activeConvIdRef.current !== id) return;
      setMessages(msgs);
    } catch (err) {
      if (seq !== convReqSeqRef.current) return;
      setSidebarError(err instanceof Error ? err.message : t('ai.errLoadMsgs'));
    }
  };

  const handleNewConv = async () => {
    abortRef.current?.abort();
    abortRef.current = null;
    resetLiveStream();
    setSidebarError(null);
    const seq = ++convReqSeqRef.current;
    try {
      const conv = await api.createConversation({
        title: t('ai.newConvDefault'),
        scope_type: scopeType,
        scope_target_id: activePage?.id || null,
      });
      if (seq !== convReqSeqRef.current) return;
      setConversations((prev) => [conv, ...prev]);
      setActiveConvId(conv.id);
      activeConvIdRef.current = conv.id;
      setMessages([]);
      setShowConvList(false);
    } catch (err) {
      if (seq !== convReqSeqRef.current) return;
      setSidebarError(err instanceof Error ? err.message : t('ai.errCreateConv'));
    }
  };

  const handleStop = () => {
    abortRef.current?.abort();
    abortRef.current = null;
    const partial = liveAccRef.current.trim();
    if (partial) {
      setMessages((prev) => [
        ...prev,
        {
          id: `stopped-${Date.now()}`,
          conversation_id: activeConvId,
          role: 'assistant',
          content: `${partial}\n\n*${t('ai.stoppedNote')}*`,
          citations: liveCitationsRef.current,
          pending_actions: [],
          action_status: 'none',
          created_at: new Date().toISOString(),
        },
      ]);
    }
    resetLiveStream();
  };

  const handleSend = async () => {
    const text = input.trim();
    if (!text || streaming) return;

    setSidebarError(null);
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;

    setStreaming(true);
    setToolStatus(t('ai.connecting'));
    setLiveAssistantText('');
    setLiveThinking('');
    setShowThinking(false);
    setLiveCitations([]);
    setLiveActions([]);
    liveAccRef.current = '';
    liveCitationsRef.current = [];

    let convId = activeConvId;
    let acc = '';
    let receivedTerminal = false;

    try {
      if (!convId) {
        const conv = await api.createConversation({
          title: text.slice(0, 20),
          scope_type: scopeType,
          scope_target_id: activePage?.id || null,
        });
        setConversations((prev) => [conv, ...prev]);
        convId = conv.id;
        setActiveConvId(conv.id);
        activeConvIdRef.current = conv.id;
        if (ctrl.signal.aborted || abortRef.current !== ctrl) return;
      }

      const tempUserMsg: AIMessage = {
        id: `local-${Date.now()}`,
        conversation_id: convId,
        role: 'user',
        content: text,
        citations: [],
        pending_actions: [],
        action_status: 'none',
        created_at: new Date().toISOString(),
      };
      setMessages((prev) => [...prev, tempUserMsg]);
      setInput('');

      await streamSSE(
        `/api/v1/ai/conversations/${convId}/messages`,
        {
          content: text,
          scope_type: scopeType,
          scope_target_id: activePage?.id || '',
        },
        {
          signal: ctrl.signal,
          onEvent: (evt, data) => {
            if (evt === 'citations' && Array.isArray(data)) {
              const cits = data as Citation[];
              liveCitationsRef.current = cits;
              setLiveCitations(cits);
            } else if (evt === 'tool_status' && data && typeof data === 'object') {
              const lbl = (data as { label?: string }).label || t('ai.processing');
              setToolStatus(t('ai.toolWorking', { label: lbl }));
            } else if (evt === 'thinking' && data && typeof data === 'object' && 'text' in data) {
              setLiveThinking((prev) => prev + String((data as { text: string }).text));
            } else if (evt === 'delta' && data && typeof data === 'object' && 'text' in data) {
              setToolStatus('');
              acc += String((data as { text: string }).text);
              liveAccRef.current = acc;
              setLiveAssistantText(acc);
            } else if (evt === 'pending_actions' && Array.isArray(data)) {
              setLiveActions(data as PendingAction[]);
            } else if (evt === 'done' && data && typeof data === 'object') {
              receivedTerminal = true;
              const saved = data as AIMessage;
              const hasContent = Boolean(saved.content && saved.content.trim());
              const hasActions = Boolean(saved.pending_actions && saved.pending_actions.length > 0);
              const normalized: AIMessage =
                hasContent || hasActions
                  ? saved
                  : {
                      ...saved,
                      content: t('ai.emptyReplyWarning'),
                    };
              setMessages((prev) => [...prev, normalized]);
              setLiveAssistantText('');
              setLiveThinking('');
              setLiveCitations([]);
              setLiveActions([]);
              setToolStatus('');
              liveAccRef.current = '';
              liveCitationsRef.current = [];
              void api.listConversations().then(setConversations).catch(() => {});
            } else if (evt === 'error' && data && typeof data === 'object' && 'error' in data) {
              receivedTerminal = true;
              setMessages((prev) => [
                ...prev,
                {
                  id: `err-${Date.now()}`,
                  conversation_id: convId,
                  role: 'assistant',
                  content: `⚠️ ${String((data as { error: string }).error)}`,
                  citations: [],
                  pending_actions: [],
                  action_status: 'none',
                  created_at: new Date().toISOString(),
                },
              ]);
            }
          },
        },
      );

      if (!receivedTerminal && !ctrl.signal.aborted && abortRef.current === ctrl) {
        setMessages((prev) => [
          ...prev,
          {
            id: `partial-${Date.now()}`,
            conversation_id: convId,
            role: 'assistant',
            content: acc.trim() ? acc : t('ai.streamInterruptedWarning'),
            citations: liveCitationsRef.current,
            pending_actions: [],
            action_status: 'none',
            created_at: new Date().toISOString(),
          },
        ]);
      }
    } catch (err) {
      if ((err as Error).name === 'AbortError' || ctrl.signal.aborted || abortRef.current !== ctrl) return;
      const errMsg = err instanceof Error ? err.message : t('ai.errChat');
      if (!convId) {
        setSidebarError(errMsg);
      } else {
        setMessages((prev) => [
          ...prev,
          {
            id: `err-${Date.now()}`,
            conversation_id: convId,
            role: 'assistant',
            content: `⚠️ ${errMsg}`,
            citations: [],
            pending_actions: [],
            action_status: 'none',
            created_at: new Date().toISOString(),
          },
        ]);
      }
    } finally {
      if (!ctrl.signal.aborted && abortRef.current === ctrl) {
        resetLiveStream();
      }
    }
  };

  const handleConfirm = async (msgId: string, actionId: string) => {
    const convId = activeConvIdRef.current;
    if (!convId || busyActionId) return;
    setBusyActionId(actionId);
    setSidebarError(null);
    try {
      await flushPendingSave();
      const res = await api.confirmAction(convId, msgId, actionId);
      if (activeConvIdRef.current === convId) {
        setMessages((prev) => prev.map((m) => (m.id === msgId ? res.message : m)));
      }
      if (res.action?.tool_name === 'create_page') {
        await loadTree();
      } else {
        await refreshActivePage();
      }
    } catch (err) {
      setSidebarError(err instanceof Error ? err.message : t('ai.errConfirmAction'));
      if (activeConvIdRef.current === convId) {
        try {
          const latest = await api.listMessages(convId);
          if (activeConvIdRef.current === convId) setMessages(latest);
        } catch {
          // ignore reload failure
        }
      }
    } finally {
      setBusyActionId(null);
    }
  };

  const handleReject = async (msgId: string, actionId: string) => {
    const convId = activeConvIdRef.current;
    if (!convId || busyActionId) return;
    setBusyActionId(actionId);
    setSidebarError(null);
    try {
      const res = await api.rejectAction(convId, msgId, actionId);
      if (activeConvIdRef.current === convId) {
        setMessages((prev) => prev.map((m) => (m.id === msgId ? res.message : m)));
      }
    } catch (err) {
      setSidebarError(err instanceof Error ? err.message : t('ai.errRejectAction'));
    } finally {
      setBusyActionId(null);
    }
  };

  return (
    <div className="h-full flex flex-col bg-white dark:bg-[#202020] border-l border-slate-200 dark:border-zinc-800">
      {/* Header */}
      <div className="flex items-center justify-between px-3.5 py-2.5 border-b border-slate-200 dark:border-zinc-800">
        <div className="flex items-center gap-2 text-xs font-semibold">
          <Sparkles className="w-4 h-4 text-purple-600 dark:text-purple-400" />
          <span>{t('ai.title')}</span>
        </div>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => setShowConvList((v) => !v)}
            className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
            title={t('ai.historyTitle')}
          >
            <History className="w-4 h-4" />
          </button>
          <button
            type="button"
            onClick={() => void handleNewConv()}
            className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
            title={t('ai.newConvTitle')}
          >
            <MessageSquarePlus className="w-4 h-4" />
          </button>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
      </div>

      {/* History drawer */}
      {showConvList && (
        <div className="border-b border-slate-200 dark:border-zinc-800 bg-slate-50/70 dark:bg-zinc-900/60 max-h-56 overflow-y-auto p-2 space-y-1">
          {conversations.length === 0 ? (
            <div className="text-xs text-slate-400 p-2 text-center">{t('ai.noHistory')}</div>
          ) : (
            conversations.map((c) => (
              <div
                key={c.id}
                onClick={() => void handleSelectConv(c.id)}
                className={`flex items-center justify-between px-2.5 py-1.5 rounded-lg text-xs cursor-pointer ${
                  c.id === activeConvId
                    ? 'bg-purple-50 dark:bg-purple-950/40 text-purple-700 dark:text-purple-200'
                    : 'hover:bg-slate-100 dark:hover:bg-zinc-800'
                }`}
              >
                <span className="truncate flex-1">{c.title}</span>
                <button
                  type="button"
                  onClick={async (e) => {
                    e.stopPropagation();
                    try {
                      await api.deleteConversation(c.id);
                      const next = conversations.filter((x) => x.id !== c.id);
                      setConversations(next);
                      if (activeConvIdRef.current === c.id) {
                        if (next[0]) {
                          await handleSelectConv(next[0].id, false);
                        } else {
                          abortRef.current?.abort();
                          abortRef.current = null;
                          resetLiveStream();
                          setActiveConvId('');
                          activeConvIdRef.current = '';
                          setMessages([]);
                        }
                      }
                    } catch (err) {
                      setSidebarError(err instanceof Error ? err.message : t('ai.errDeleteConv'));
                    }
                  }}
                  className="p-1 text-slate-400 hover:text-rose-500"
                >
                  <Trash2 className="w-3 h-3" />
                </button>
              </div>
            ))
          )}
        </div>
      )}

      {/* Scope Bar */}
      <div className="flex items-center gap-1 px-3 py-2 border-b border-slate-100 dark:border-zinc-800/80 text-[11px]">
        <span className="text-slate-400 mr-1">{t('ai.scopeLabel')}</span>
        {(
          [
            { k: 'current_page', l: t('ai.scope.current_page') },
            { k: 'folder', l: t('ai.scope.folder') },
            { k: 'all', l: t('ai.scope.all') },
          ] as const
        ).map((s) => (
          <button
            key={s.k}
            type="button"
            onClick={() => setScopeType(s.k)}
            className={`px-2 py-0.5 rounded-full transition ${
              scopeType === s.k
                ? 'bg-purple-100 dark:bg-purple-950/70 text-purple-700 dark:text-purple-200 font-medium'
                : 'text-slate-500 hover:bg-slate-100 dark:hover:bg-zinc-800'
            }`}
          >
            {s.l}
          </button>
        ))}
      </div>

      {/* Messages */}
      <div className="flex-1 overflow-y-auto p-3.5 space-y-4">
        {sidebarError && (
          <div className="flex items-start gap-2 rounded-xl border border-rose-200 dark:border-rose-900/60 bg-rose-50 dark:bg-rose-950/40 px-3 py-2 text-xs text-rose-700 dark:text-rose-200">
            <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
            <span className="flex-1 break-all">{sidebarError}</span>
            <button
              type="button"
              onClick={() => setSidebarError(null)}
              className="text-rose-400 hover:text-rose-600"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        )}

        {messages.length === 0 && !streaming && (
          <div className="py-8 px-2 text-center space-y-3">
            <div className="w-10 h-10 mx-auto rounded-2xl bg-purple-50 dark:bg-purple-950/50 flex items-center justify-center text-purple-600">
              <Sparkles className="w-5 h-5" />
            </div>
            <div className="text-xs font-medium text-slate-600 dark:text-zinc-300">
              {t('ai.welcomePrompt')}
            </div>
            <div className="space-y-1.5 text-[11px]">
              {[t('ai.suggest1'), t('ai.suggest2'), t('ai.suggest3')].map((q) => (
                <button
                  key={q}
                  type="button"
                  onClick={() => setInput(q)}
                  className="block w-full text-left px-3 py-2 rounded-xl border border-slate-200 dark:border-zinc-800 hover:border-purple-300 dark:hover:border-purple-700 text-slate-500 dark:text-zinc-400 transition"
                >
                  {q}
                </button>
              ))}
            </div>
          </div>
        )}

        {messages.map((m) => (
          <MessageBubble
            key={m.id}
            msg={m}
            busyActionId={busyActionId}
            onNavigatePage={onNavigatePage}
            onConfirm={(actionId) => void handleConfirm(m.id, actionId)}
            onReject={(actionId) => void handleReject(m.id, actionId)}
          />
        ))}

        {streaming && (
          <div className="space-y-2">
            {liveCitations.length > 0 && (
              <CitationPills citations={liveCitations} onNavigatePage={onNavigatePage} />
            )}

            <div className="rounded-xl border border-purple-200/70 dark:border-purple-900/50 bg-purple-50/60 dark:bg-purple-950/25 px-3 py-2 space-y-1.5">
              <div className="flex items-center justify-between gap-2 text-[11px] text-purple-700 dark:text-purple-300">
                <div className="flex items-center gap-1.5 min-w-0">
                  <Loader2 className="w-3.5 h-3.5 animate-spin shrink-0" />
                  <span className="truncate font-medium">
                    {toolStatus ||
                      (liveAssistantText
                        ? t('ai.generating')
                        : liveThinking
                          ? t('ai.deepThinking')
                          : t('ai.connectingModel'))}
                  </span>
                </div>
                <span className="text-[10px] opacity-75 shrink-0 tabular-nums">{elapsedSec}s</span>
              </div>

              {liveThinking && (
                <div>
                  <button
                    type="button"
                    onClick={() => setShowThinking((v) => !v)}
                    className="inline-flex items-center gap-1 text-[10px] text-purple-600/80 dark:text-purple-300/80 hover:underline"
                  >
                    {showThinking ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                    <span>{showThinking ? t('ai.hideThinking') : t('ai.showThinking')}</span>
                  </button>
                  {showThinking && (
                    <div className="mt-1 rounded-lg bg-white/80 dark:bg-zinc-900/60 border border-purple-100 dark:border-purple-900/40 p-2 text-[11px] text-slate-500 dark:text-zinc-400 max-h-28 overflow-y-auto whitespace-pre-wrap">
                      {liveThinking}
                    </div>
                  )}
                </div>
              )}
            </div>

            {liveAssistantText && (
              <div className="rounded-xl bg-slate-50 dark:bg-zinc-800/60 p-3">
                <MarkdownView
                  content={liveAssistantText}
                  size="xs"
                  citations={liveCitations}
                  onNavigatePage={onNavigatePage}
                />
              </div>
            )}

            {liveActions.map((act) => (
              <ActionCard key={act.id} action={act} disabled />
            ))}
          </div>
        )}
        <div ref={bottomRef} />
      </div>

      {/* Input */}
      <div className="p-3 border-t border-slate-200 dark:border-zinc-800">
        <div className="flex items-end gap-2 rounded-xl border border-slate-200 dark:border-zinc-700 bg-slate-50/70 dark:bg-zinc-900 px-3 py-2">
          <textarea
            rows={2}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                e.preventDefault();
                void handleSend();
              }
            }}
            placeholder={t('ai.inputPlaceholder')}
            className="flex-1 bg-transparent text-xs outline-none resize-none leading-relaxed"
          />
          {streaming ? (
            <button
              type="button"
              onClick={handleStop}
              title={t('ai.stopTitle')}
              className="p-2 rounded-lg bg-rose-600 hover:bg-rose-700 text-white transition shrink-0"
            >
              <Square className="w-3.5 h-3.5 fill-current" />
            </button>
          ) : (
            <button
              type="button"
              disabled={!input.trim()}
              onClick={() => void handleSend()}
              className="p-2 rounded-lg bg-purple-600 hover:bg-purple-700 disabled:opacity-40 text-white transition shrink-0"
            >
              <Send className="w-3.5 h-3.5" />
            </button>
          )}
        </div>
      </div>
    </div>
  );
};

const MessageBubble: React.FC<{
  msg: AIMessage;
  busyActionId: string | null;
  onNavigatePage: (pageId: string) => void;
  onConfirm: (actionId: string) => void;
  onReject: (actionId: string) => void;
}> = ({ msg, busyActionId, onNavigatePage, onConfirm, onReject }) => {
  if (msg.role === 'user') {
    return (
      <div className="flex justify-end">
        <div className="max-w-[85%] rounded-2xl rounded-tr-sm bg-blue-600 text-white px-3.5 py-2 text-xs leading-relaxed whitespace-pre-wrap">
          {msg.content}
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-2">
      {msg.citations && msg.citations.length > 0 && (
        <CitationPills citations={msg.citations} onNavigatePage={onNavigatePage} />
      )}
      {msg.content && (
        <div className="rounded-xl bg-slate-50 dark:bg-zinc-800/60 p-3">
          <MarkdownView
            content={msg.content}
            size="xs"
            citations={msg.citations}
            onNavigatePage={onNavigatePage}
          />
        </div>
      )}
      {msg.pending_actions?.map((act) => (
        <ActionCard
          key={act.id}
          action={act}
          disabled={busyActionId === act.id}
          onConfirm={() => onConfirm(act.id)}
          onReject={() => onReject(act.id)}
          onNavigateResult={(id) => onNavigatePage(id)}
        />
      ))}
    </div>
  );
};

const CitationPills: React.FC<{
  citations: Citation[];
  onNavigatePage: (pageId: string) => void;
}> = ({ citations, onNavigatePage }) => (
  <div className="flex flex-wrap gap-1">
    {citations.map((c) => (
      <button
        key={`${c.index}-${c.page_id}`}
        type="button"
        onClick={() => onNavigatePage(c.page_id)}
        title={c.snippet}
        className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-blue-50 dark:bg-blue-950/50 border border-blue-200/70 dark:border-blue-800/60 text-[11px] text-blue-700 dark:text-blue-300 hover:underline"
      >
        <span>[{c.index}]</span>
        <FileText className="w-2.5 h-2.5" />
        <span className="truncate max-w-32">{c.page_title}</span>
      </button>
    ))}
  </div>
);

const ActionCard: React.FC<{
  action: PendingAction;
  disabled?: boolean;
  onConfirm?: () => void;
  onReject?: () => void;
  onNavigateResult?: (pageId: string) => void;
}> = ({ action, disabled, onConfirm, onReject, onNavigateResult }) => {
  const { t } = useI18n();
  const [expanded, setExpanded] = useState(false);

  return (
    <div className="rounded-xl border border-amber-200 dark:border-amber-800/60 bg-amber-50/60 dark:bg-amber-950/20 p-3 space-y-2 text-xs">
      <div className="flex items-start justify-between gap-2">
        <div className="font-medium text-amber-900 dark:text-amber-200">{action.description}</div>
        <span
          className={`px-1.5 py-0.5 rounded text-[10px] shrink-0 ${
            action.status === 'executed'
              ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
              : action.status === 'rejected'
                ? 'bg-slate-200 text-slate-600 dark:bg-zinc-800 dark:text-zinc-400'
                : action.status === 'failed'
                  ? 'bg-rose-100 text-rose-700'
                  : 'bg-amber-200/70 text-amber-900 dark:bg-amber-900/60 dark:text-amber-200'
          }`}
        >
          {action.status === 'executed'
            ? t('ai.action.executed')
            : action.status === 'rejected'
              ? t('ai.action.rejected')
              : action.status === 'failed'
                ? t('ai.action.failed')
                : t('ai.action.pending')}
        </span>
      </div>

      <button
        type="button"
        onClick={() => setExpanded((v) => !v)}
        className="text-[11px] text-slate-500 hover:underline"
      >
        {expanded ? t('ai.action.hideDiff') : t('ai.action.showDiff')}
      </button>

      {expanded && (
        <pre className="rounded-lg bg-white/80 dark:bg-zinc-900 p-2 text-[11px] overflow-x-auto max-h-40 whitespace-pre-wrap">
          {JSON.stringify(action.args, null, 2)}
        </pre>
      )}

      {action.result_note && (
        <div className="text-[11px] text-slate-600 dark:text-zinc-300 flex items-center justify-between">
          <span>{action.result_note}</span>
          {action.result_id && onNavigateResult && (
            <button
              type="button"
              onClick={() => onNavigateResult(action.result_id!)}
              className="text-blue-600 hover:underline"
            >
              {t('ai.action.viewResult')}
            </button>
          )}
        </div>
      )}

      {action.status === 'pending' && !disabled && (
        <div className="flex items-center gap-2 pt-1">
          <button
            type="button"
            onClick={onConfirm}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-[11px] font-medium"
          >
            <CheckCircle2 className="w-3.5 h-3.5" />
            {t('ai.action.confirm')}
          </button>
          <button
            type="button"
            onClick={onReject}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800 text-[11px]"
          >
            <XCircle className="w-3.5 h-3.5" />
            {t('common.cancel')}
          </button>
        </div>
      )}
    </div>
  );
};
