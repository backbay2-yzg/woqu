import React, { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { EditorContent, useEditor, type Range } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import Placeholder from '@tiptap/extension-placeholder';
import TaskList from '@tiptap/extension-task-list';
import TaskItem from '@tiptap/extension-task-item';
import Table from '@tiptap/extension-table';
import TableRow from '@tiptap/extension-table-row';
import TableCell from '@tiptap/extension-table-cell';
import TableHeader from '@tiptap/extension-table-header';
import Image from '@tiptap/extension-image';
import Link from '@tiptap/extension-link';
import Highlight from '@tiptap/extension-highlight';
import TextStyle from '@tiptap/extension-text-style';
import Color from '@tiptap/extension-color';
import Underline from '@tiptap/extension-underline';
import TextAlign from '@tiptap/extension-text-align';
import {
  ArrowDownToLine,
  ArrowLeftToLine,
  ArrowRightToLine,
  ArrowUpToLine,
  Sparkles,
  Table2,
  Trash2,
  X,
} from 'lucide-react';

import { api, streamSSE } from '@/lib/api';
import { t as translate, useI18n } from '@/lib/i18n';
import { isSafeImageSrc, markdownToInsertContent, markdownToTipTapNodes } from '@/lib/markdown';
import { toast } from '@/stores/toastStore';
import type { AIPromptTemplate, PageTreeItem, TipTapJSON } from '@/types';

const SafeImage = Image.extend({
  renderHTML({ HTMLAttributes }) {
    const src = typeof HTMLAttributes.src === 'string' ? HTMLAttributes.src : '';
    if (!src || !isSafeImageSrc(src)) {
      return ['span', { class: 'inline-block text-xs text-slate-400 italic' }, '[已拦截不安全的图片链接]'];
    }
    return ['img', { ...this.options.HTMLAttributes, ...HTMLAttributes }];
  },
});
import { UniqueBlockId } from './UniqueBlockId';
import {
  BookmarkExtension,
  CalloutExtension,
  ColumnExtension,
  ColumnsExtension,
  CustomCodeBlockExtension,
  FileBlockExtension,
  MathBlockExtension,
  MathInlineExtension,
  ToggleExtension,
  createInlineDatabaseExtension,
  createPageMentionExtension,
} from './nodes/CustomNodes';
import { createSlashCommandExtension, type SlashHelpers } from './SlashCommand';
import { createPageMentionSuggestion } from './PageMentionSuggestion';
import { BubbleToolbar, type SelectionSnapshot } from './BubbleToolbar';
import { AiDiffPanel } from './AiDiffPanel';
import { DragHandle } from './DragHandle';

export interface BlockEditorProps {
  pageId: string;
  initialContent: TipTapJSON;
  editable?: boolean;
  allPages?: PageTreeItem[];
  promptTemplates?: AIPromptTemplate[];
  onChangeContent?: (json: TipTapJSON) => void;
  onNavigatePage?: (pageId: string) => void;
  onHeadingsChange?: (headings: Array<{ id: string; text: string; level: number }>) => void;
  onTriggerSummarize?: () => void;
  renderInlineDatabase?: (databaseId: string, readonly: boolean) => React.ReactNode;
}

interface AiPreviewState {
  title: string;
  originalText: string;
  generatedText: string;
  thinkingText: string;
  streaming: boolean;
  error: string | null;
  range: { from: number; to: number };
  lastPrompt: { sys: string; user: string; context: string };
}

export const BlockEditor: React.FC<BlockEditorProps> = ({
  pageId,
  initialContent,
  editable = true,
  allPages = [],
  promptTemplates = [],
  onChangeContent,
  onNavigatePage,
  onHeadingsChange,
  onTriggerSummarize,
  renderInlineDatabase,
}) => {
  const { t } = useI18n();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const imageInputRef = useRef<HTMLInputElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const pendingInsertRangeRef = useRef<Range | null>(null);

  const allPagesRef = useRef(allPages);
  allPagesRef.current = allPages;

  const onNavigateRef = useRef(onNavigatePage);
  onNavigateRef.current = onNavigatePage;

  const onChangeRef = useRef(onChangeContent);
  onChangeRef.current = onChangeContent;

  const onHeadingsRef = useRef(onHeadingsChange);
  onHeadingsRef.current = onHeadingsChange;

  const onSummarizeRef = useRef(onTriggerSummarize);
  onSummarizeRef.current = onTriggerSummarize;

  const renderInlineDBRef = useRef(renderInlineDatabase);
  renderInlineDBRef.current = renderInlineDatabase;

  const editableRef = useRef(editable);
  editableRef.current = editable;

  const [aiPreview, setAiPreview] = useState<AiPreviewState | null>(null);
  const [aiElapsedSec, setAiElapsedSec] = useState(0);
  const [slashPromptOpen, setSlashPromptOpen] = useState<{ range: Range } | null>(null);
  const [slashPromptInput, setSlashPromptInput] = useState('');
  const [inTable, setInTable] = useState(false);
  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => {
    if (!aiPreview?.streaming) {
      setAiElapsedSec(0);
      return;
    }
    const startedAt = Date.now();
    const timer = window.setInterval(() => {
      setAiElapsedSec(Math.floor((Date.now() - startedAt) / 1000));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [aiPreview?.streaming]);

  useEffect(() => {
    return () => abortRef.current?.abort();
  }, []);

  const helpersRef = useRef<SlashHelpers>({
    onTriggerSlashAI: () => {},
    onTriggerSummarize: () => onSummarizeRef.current?.(),
    onUploadImage: () => {},
    onUploadFile: () => {},
    onInsertInlineDatabase: () => {},
  });

  const extensions = useMemo(
    () => [
      StarterKit.configure({ codeBlock: false }),
      Placeholder.configure({
        placeholder: ({ node }) => {
          if (!editableRef.current) return '';
          return node.type.name === 'heading'
            ? translate('editor.placeholderHeading')
            : translate('editor.placeholderBody');
        },
      }),
      TaskList,
      TaskItem.configure({ nested: true }),
      Table.configure({ resizable: true }),
      TableRow,
      TableCell,
      TableHeader,
      SafeImage.configure({ HTMLAttributes: { class: 'rounded-lg max-w-full my-3 shadow-sm' } }),
      Link.configure({ openOnClick: false, HTMLAttributes: { class: 'text-blue-600 dark:text-blue-400 underline' } }),
      Highlight.configure({ multicolor: true }),
      TextStyle,
      Color,
      Underline,
      TextAlign.configure({ types: ['heading', 'paragraph'] }),
      UniqueBlockId,
      CalloutExtension,
      ToggleExtension,
      ColumnExtension,
      ColumnsExtension,
      CustomCodeBlockExtension,
      MathBlockExtension,
      MathInlineExtension,
      BookmarkExtension,
      FileBlockExtension,
      createPageMentionExtension((id) => onNavigateRef.current?.(id)),
      createInlineDatabaseExtension((dbId, ro) =>
        renderInlineDBRef.current ? renderInlineDBRef.current(dbId, ro) : null,
      ),
      createSlashCommandExtension(() => helpersRef.current),
      createPageMentionSuggestion(() => allPagesRef.current),
    ],
    [],
  );

  const editor = useEditor(
    {
      extensions,
      content: initialContent,
      editable,
      onUpdate: ({ editor: ed }) => {
        onChangeRef.current?.(ed.getJSON() as TipTapJSON);
        extractAndEmitHeadings(ed);
      },
      onCreate: ({ editor: ed }) => {
        extractAndEmitHeadings(ed);
      },
    },
    [pageId, editable],
  );

  const extractAndEmitHeadings = (ed: NonNullable<typeof editor>) => {
    if (!onHeadingsRef.current) return;
    const headings: Array<{ id: string; text: string; level: number }> = [];
    ed.state.doc.descendants((node) => {
      if (node.type.name === 'heading') {
        const text = node.textContent.trim();
        if (text) {
          headings.push({
            id: (node.attrs.blockId as string) || `h-${headings.length}`,
            text,
            level: (node.attrs.level as number) || 1,
          });
        }
      }
    });
    onHeadingsRef.current(headings);
  };

  useEffect(() => {
    if (!editor || !editable) {
      setInTable(false);
      return;
    }
    const syncTableState = () => {
      setInTable(editor.isActive('table'));
    };
    syncTableState();
    editor.on('selectionUpdate', syncTableState);
    editor.on('transaction', syncTableState);
    return () => {
      editor.off('selectionUpdate', syncTableState);
      editor.off('transaction', syncTableState);
    };
  }, [editor, editable]);

  useEffect(() => {
    if (!editor) return;
    helpersRef.current = {
      onTriggerSlashAI: (mode, range) => {
        if (mode === 'continue') {
          editor.chain().focus().deleteRange(range).run();
          const safePos = Math.max(0, Math.min(range.from, editor.state.doc.content.size));
          const beforeText = editor.state.doc.textBetween(
            Math.max(0, safePos - 1500),
            safePos,
            '\n',
          );
          void runAIStream(
            'AI 智能续写',
            '',
            '请根据上文语境，自然流畅地续写下一段内容，风格与前文保持一致。',
            '',
            beforeText,
            { from: safePos, to: safePos },
          );
        } else {
          setSlashPromptOpen({ range });
          setSlashPromptInput('');
        }
      },
      onTriggerSummarize: () => onSummarizeRef.current?.(),
      onUploadImage: (range) => {
        pendingInsertRangeRef.current = range;
        imageInputRef.current?.click();
      },
      onUploadFile: (range) => {
        pendingInsertRangeRef.current = range;
        fileInputRef.current?.click();
      },
      onInsertInlineDatabase: async (range) => {
        editor.chain().focus().deleteRange(range).run();
        try {
          const full = await api.createDatabase({
            page_id: pageId,
            title: '内嵌多维表格',
            icon: '🗃️',
            is_inline: true,
          });
          if (editor.isDestroyed) return;
          editor
            .chain()
            .focus()
            .insertContent({
              type: 'inlineDatabase',
              attrs: { databaseId: full.database.id, title: full.database.title },
            })
            .run();
        } catch (err) {
          toast.error(err instanceof Error ? err.message : '创建内嵌多维数据库失败');
        }
      },
    };
  }, [editor, pageId]);

  const runAIStream = async (
    title: string,
    systemPrompt: string,
    userPrompt: string,
    selection: string,
    contextText: string,
    range: { from: number; to: number },
  ) => {
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;

    setAiPreview({
      title,
      originalText: selection,
      generatedText: '',
      thinkingText: '',
      streaming: true,
      error: null,
      range,
      lastPrompt: { sys: systemPrompt, user: userPrompt, context: contextText },
    });

    let acc = '';
    let gotDone = false;
    let gotErr = false;
    try {
      await streamSSE(
        '/api/v1/ai/stream',
        {
          task: 'writing',
          system_prompt: systemPrompt,
          user_prompt: userPrompt,
          selection,
          context: contextText,
        },
        {
          signal: ctrl.signal,
          onEvent: (evt, data) => {
            if (evt === 'thinking' && data && typeof data === 'object' && 'text' in data) {
              const t = String((data as { text: string }).text);
              setAiPreview((prev) => (prev ? { ...prev, thinkingText: prev.thinkingText + t } : null));
            } else if (evt === 'delta' && data && typeof data === 'object' && 'text' in data) {
              acc += String((data as { text: string }).text);
              setAiPreview((prev) => (prev ? { ...prev, generatedText: acc } : null));
            } else if (evt === 'done') {
              gotDone = true;
              if (!acc && data && typeof data === 'object' && 'text' in data) {
                acc = String((data as { text: string }).text);
              }
              setAiPreview((prev) => (prev ? { ...prev, generatedText: acc, streaming: false } : null));
            } else if (evt === 'error' && data && typeof data === 'object' && 'error' in data) {
              gotErr = true;
              setAiPreview((prev) =>
                prev
                  ? { ...prev, streaming: false, error: String((data as { error: string }).error) }
                  : null,
              );
            }
          },
        },
      );
      if (ctrl.signal.aborted || abortRef.current !== ctrl) return;
      if (!gotDone && !gotErr && !acc) {
        setAiPreview((prev) =>
          prev ? { ...prev, streaming: false, error: '模型未返回有效内容，请检查模型配置后重试' } : null,
        );
      } else {
        setAiPreview((prev) => (prev ? { ...prev, streaming: false } : null));
      }
    } catch (err) {
      if ((err as Error).name === 'AbortError' || ctrl.signal.aborted || abortRef.current !== ctrl) return;
      setAiPreview((prev) =>
        prev
          ? {
              ...prev,
              streaming: false,
              error: err instanceof Error ? err.message : 'AI 调用失败',
            }
          : null,
      );
    }
  };

  const handleUploadPicked = async (e: React.ChangeEvent<HTMLInputElement>, isImage: boolean) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file || !editor || editor.isDestroyed) return;
    const range = pendingInsertRangeRef.current;
    pendingInsertRangeRef.current = null;
    try {
      const asset = await api.uploadAsset(file, pageId);
      if (editor.isDestroyed) return;
      const chain = editor.chain().focus();
      const docSize = editor.state.doc.content.size;
      if (range && range.from >= 0 && range.to <= docSize) {
        chain.deleteRange(range);
      }
      if (isImage) {
        if (!isSafeImageSrc(asset.url)) {
          toast.error('图片链接格式不安全，已取消插入');
          return;
        }
        chain.setImage({ src: asset.url, alt: asset.filename }).run();
      } else {
        chain
          .insertContent({
            type: 'fileBlock',
            attrs: {
              url: asset.url,
              name: asset.filename,
              size: asset.size_bytes,
              mimeType: asset.mime_type,
            },
          })
          .run();
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '上传失败');
    }
  };

  const handleRunBubbleAI = (
    title: string,
    sysPrompt: string,
    userPrompt: string,
    snapshot?: SelectionSnapshot,
  ) => {
    if (!editor) return;
    const from = snapshot?.from ?? editor.state.selection.from;
    const to = snapshot?.to ?? editor.state.selection.to;
    const selectedText = snapshot?.text ?? editor.state.doc.textBetween(from, to, '\n');
    if (!selectedText.trim()) return;
    void runAIStream(title, sysPrompt, userPrompt, selectedText, '', { from, to });
  };

  const handleSlashPromptSubmit = () => {
    if (!editor || editor.isDestroyed || !slashPromptOpen || !slashPromptInput.trim()) return;
    const { range } = slashPromptOpen;
    const prompt = slashPromptInput.trim();
    setSlashPromptOpen(null);
    const docSize = editor.state.doc.content.size;
    const safeRange = {
      from: Math.max(0, Math.min(range.from, docSize)),
      to: Math.max(0, Math.min(range.to, docSize)),
    };
    editor.chain().focus().deleteRange(safeRange).run();
    const safePos = Math.max(0, Math.min(safeRange.from, editor.state.doc.content.size));
    const context = editor.state.doc.textBetween(Math.max(0, safePos - 1200), safePos, '\n');
    void runAIStream('AI 创作助手', '', prompt, '', context, { from: safePos, to: safePos });
  };

  if (!editor) return null;

  return (
    <div ref={containerRef} className="woqu-editor relative">
      <input
        ref={imageInputRef}
        type="file"
        accept="image/*"
        className="hidden"
        onChange={(e) => void handleUploadPicked(e, true)}
      />
      <input
        ref={fileInputRef}
        type="file"
        className="hidden"
        onChange={(e) => void handleUploadPicked(e, false)}
      />

      <DragHandle
        editor={editor}
        pageId={pageId}
        containerRef={containerRef}
        onAskAI={(blockText, range) => {
          const pos = editor.state.selection.to;
          void runAIStream(
            'AI 优化段落',
            '',
            '请润色并优化这段文字的表达，使之更加清晰专业。',
            blockText,
            '',
            range ?? { from: pos, to: pos },
          );
        }}
      />

      {editable && (
        <BubbleToolbar
          editor={editor}
          promptTemplates={promptTemplates}
          onRunAiPrompt={handleRunBubbleAI}
        />
      )}

      {editable && inTable && (
        <div
          role="toolbar"
          aria-label={t('editor.table.label')}
          className="no-print sticky top-2 z-20 mb-2 flex flex-wrap items-center gap-1 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white/95 dark:bg-zinc-900/95 backdrop-blur px-2.5 py-1.5 shadow-md text-[11px]"
        >
          <span className="inline-flex items-center gap-1 text-slate-400 font-medium pr-1.5 mr-0.5 border-r border-slate-200 dark:border-zinc-700">
            <Table2 className="w-3.5 h-3.5 text-blue-500" />
            {t('editor.table.label')}
          </span>
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => editor.chain().focus().addRowBefore().run()}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-600 dark:text-zinc-300"
          >
            <ArrowUpToLine className="w-3 h-3" />
            {t('editor.table.addRowBefore')}
          </button>
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => editor.chain().focus().addRowAfter().run()}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-600 dark:text-zinc-300"
          >
            <ArrowDownToLine className="w-3 h-3" />
            {t('editor.table.addRowAfter')}
          </button>
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => editor.chain().focus().deleteRow().run()}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg hover:bg-rose-50 dark:hover:bg-rose-950/40 text-slate-600 dark:text-zinc-300 hover:text-rose-600"
          >
            {t('editor.table.deleteRow')}
          </button>
          <div className="h-3.5 w-px bg-slate-200 dark:bg-zinc-700 mx-0.5" />
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => editor.chain().focus().addColumnBefore().run()}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-600 dark:text-zinc-300"
          >
            <ArrowLeftToLine className="w-3 h-3" />
            {t('editor.table.addColBefore')}
          </button>
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => editor.chain().focus().addColumnAfter().run()}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-600 dark:text-zinc-300"
          >
            <ArrowRightToLine className="w-3 h-3" />
            {t('editor.table.addColAfter')}
          </button>
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => editor.chain().focus().deleteColumn().run()}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg hover:bg-rose-50 dark:hover:bg-rose-950/40 text-slate-600 dark:text-zinc-300 hover:text-rose-600"
          >
            {t('editor.table.deleteCol')}
          </button>
          <div className="h-3.5 w-px bg-slate-200 dark:bg-zinc-700 mx-0.5" />
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => editor.chain().focus().deleteTable().run()}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg hover:bg-rose-50 dark:hover:bg-rose-950/40 text-rose-600 dark:text-rose-400 font-medium"
          >
            <Trash2 className="w-3 h-3" />
            {t('editor.table.deleteTable')}
          </button>
        </div>
      )}

      {slashPromptOpen &&
        typeof document !== 'undefined' &&
        createPortal(
          <div className="no-print fixed bottom-5 left-1/2 -translate-x-1/2 z-50 w-[min(640px,calc(100vw-2rem))] rounded-xl border border-purple-200 dark:border-purple-800 bg-white dark:bg-zinc-900 shadow-2xl p-3 flex items-center gap-2">
            <Sparkles className="w-4 h-4 text-purple-600 shrink-0" />
            <input
              autoFocus
              type="text"
              value={slashPromptInput}
              onChange={(e) => setSlashPromptInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229) handleSlashPromptSubmit();
                if (e.key === 'Escape') setSlashPromptOpen(null);
              }}
              placeholder={t('editor.slashAiPlaceholder')}
              className="flex-1 bg-transparent text-sm outline-none"
            />
            <button
              type="button"
              onClick={handleSlashPromptSubmit}
              className="px-3 py-1 rounded-lg bg-purple-600 text-white text-xs font-medium hover:bg-purple-700"
            >
              {t('editor.generate')}
            </button>
            <button
              type="button"
              onClick={() => setSlashPromptOpen(null)}
              className="p-1 text-slate-400 hover:text-slate-600"
            >
              <X className="w-4 h-4" />
            </button>
          </div>,
          document.body,
        )}

      <EditorContent editor={editor} />

      {editable && (
        <div
          aria-hidden="true"
          onClick={() => {
            if (editor.isDestroyed) return;
            const last = editor.state.doc.lastChild;
            if (!last || last.type.name !== 'paragraph' || last.content.size > 0) {
              const endPos = editor.state.doc.content.size;
              editor
                .chain()
                .focus()
                .insertContentAt(endPos, { type: 'paragraph' })
                .focus('end')
                .run();
            } else {
              editor.chain().focus('end').run();
            }
          }}
          className="no-print h-28 cursor-text"
        />
      )}

      {aiPreview &&
        typeof document !== 'undefined' &&
        createPortal(
          <div className="no-print fixed bottom-5 left-1/2 -translate-x-1/2 z-50 w-[min(680px,calc(100vw-2rem))]">
            <AiDiffPanel
              title={aiPreview.title}
              originalText={aiPreview.originalText}
              generatedText={aiPreview.generatedText}
              streaming={aiPreview.streaming}
              thinkingText={aiPreview.thinkingText}
              elapsedSec={aiElapsedSec}
              error={aiPreview.error}
              onReplace={() => {
                if (!aiPreview.generatedText) return;
                const docSize = editor.state.doc.content.size;
                const from = Math.max(0, Math.min(aiPreview.range.from, docSize));
                const to = Math.max(from, Math.min(aiPreview.range.to, docSize));
                const isBlockBoundary = editor.state.doc.resolve(from).parent.type.name === 'doc';
                const content = markdownToInsertContent(aiPreview.generatedText, !isBlockBoundary);
                editor.chain().focus().insertContentAt({ from, to }, content).run();
                setAiPreview(null);
              }}
              onInsertBelow={() => {
                if (!aiPreview.generatedText) return;
                const docSize = editor.state.doc.content.size;
                const clampedTo = Math.max(0, Math.min(aiPreview.range.to, docSize));
                const $pos = editor.state.doc.resolve(clampedTo);
                const insertAt = $pos.depth >= 1 ? $pos.after(1) : docSize;
                const nodes = markdownToTipTapNodes(aiPreview.generatedText);
                editor.chain().focus().insertContentAt(insertAt, nodes).run();
                setAiPreview(null);
              }}
              onStop={() => {
                abortRef.current?.abort();
                setAiPreview((prev) =>
                  prev
                    ? {
                        ...prev,
                        streaming: false,
                        error: prev.generatedText ? prev.error : '已停止生成',
                      }
                    : null,
                );
              }}
              onRetry={() => {
                void runAIStream(
                  aiPreview.title,
                  aiPreview.lastPrompt.sys,
                  aiPreview.lastPrompt.user,
                  aiPreview.originalText,
                  aiPreview.lastPrompt.context,
                  aiPreview.range,
                );
              }}
              onDiscard={() => {
                abortRef.current?.abort();
                setAiPreview(null);
              }}
            />
          </div>,
          document.body,
        )}
    </div>
  );
};
