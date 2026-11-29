import React, { useEffect, useState } from 'react';
import { Node, mergeAttributes } from '@tiptap/core';
import { NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react';
import { ExternalLink, FileIcon, Globe, Sparkles } from 'lucide-react';
import { useI18n } from '@/lib/i18n';
import { isSafeHref } from '@/lib/markdown';

export function createPageMentionExtension(onNavigatePage?: (pageId: string) => void) {
  return Node.create({
    name: 'pageMention',
    group: 'inline',
    inline: true,
    atom: true,
    addAttributes() {
      return {
        id: { default: '' },
        label: { default: '无标题页面' },
        blockId: { default: '' },
      };
    },
    parseHTML() {
      return [{ tag: 'span[data-type="pageMention"]' }];
    },
    renderHTML({ HTMLAttributes }) {
      return ['span', mergeAttributes(HTMLAttributes, { 'data-type': 'pageMention' })];
    },
    addNodeView() {
      return ReactNodeViewRenderer(({ node }: NodeViewProps) => {
        const id = node.attrs.id as string;
        const label = (node.attrs.label as string) || '关联页面';
        return (
          <NodeViewWrapper as="span" className="inline-block mx-0.5 align-baseline">
            <button
              type="button"
              onClick={(e) => {
                e.preventDefault();
                if (id && onNavigatePage) onNavigatePage(id);
              }}
              className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-300 border border-blue-200/80 dark:border-blue-800/60 text-sm ${
                onNavigatePage ? 'hover:underline cursor-pointer' : 'cursor-default'
              }`}
            >
              <span>📄</span>
              <span>{label}</span>
            </button>
          </NodeViewWrapper>
        );
      });
    },
  });
}

function BookmarkView({ node, updateAttributes, editor }: NodeViewProps) {
  const { t } = useI18n();
  const url = (node.attrs.url as string) || '';
  const title = (node.attrs.title as string) || url || t('node.bookmark.defaultTitle');
  const desc = (node.attrs.description as string) || '';
  const [editing, setEditing] = useState(!url);
  const [draftUrl, setDraftUrl] = useState(url);
  const [urlError, setUrlError] = useState<string | null>(null);

  useEffect(() => {
    setDraftUrl(url);
    if (!url) setEditing(true);
  }, [url]);

  const submitBookmark = () => {
    const trimmed = draftUrl.trim();
    if (!trimmed) return;
    if (!isSafeHref(trimmed)) {
      setUrlError(t('node.bookmark.unsafeUrl'));
      return;
    }
    setUrlError(null);
    updateAttributes({ url: trimmed, title: trimmed });
    setEditing(false);
  };

  if (editing && editor.isEditable) {
    return (
      <NodeViewWrapper
        className="my-2 rounded-xl border border-slate-200 dark:border-zinc-700 bg-slate-50 dark:bg-zinc-800/50 p-3 space-y-1.5"
        contentEditable={false}
      >
        <div className="flex gap-2">
          <input
            type="url"
            value={draftUrl}
            onChange={(e) => {
              setDraftUrl(e.target.value);
              if (urlError) setUrlError(null);
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                e.preventDefault();
                submitBookmark();
              }
            }}
            placeholder={t('node.bookmark.urlPlaceholder')}
            className="flex-1 rounded-lg border border-slate-300 dark:border-zinc-600 bg-white dark:bg-zinc-900 px-3 py-1.5 text-sm outline-none"
          />
          <button
            type="button"
            onClick={submitBookmark}
            className="px-3 py-1.5 rounded-lg bg-blue-600 text-white text-xs font-medium hover:bg-blue-700"
          >
            {t('common.confirm')}
          </button>
        </div>
        {urlError && <div className="text-xs text-rose-500">{urlError}</div>}
      </NodeViewWrapper>
    );
  }

  const safe = isSafeHref(url);
  if (!safe) {
    return (
      <NodeViewWrapper className="my-2" contentEditable={false}>
        <div className="flex items-center justify-between gap-4 rounded-xl border border-slate-200 dark:border-zinc-700 bg-slate-50 dark:bg-zinc-800/40 px-4 py-3 text-xs text-slate-400">
          <div className="flex items-center gap-2 truncate">
            <Globe className="w-4 h-4 shrink-0" />
            <span className="truncate">
              {url ? t('node.bookmark.invalidLabel', { title }) : t('node.bookmark.emptyLabel')}
            </span>
          </div>
        </div>
      </NodeViewWrapper>
    );
  }

  return (
    <NodeViewWrapper className="my-2">
      <a
        href={url.trim()}
        target="_blank"
        rel="noopener noreferrer"
        contentEditable={false}
        className="flex items-center justify-between gap-4 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-800/40 hover:bg-slate-50 dark:hover:bg-zinc-800/80 px-4 py-3 transition no-underline group"
      >
        <div className="min-w-0 flex-1">
          <div className="font-medium text-sm text-slate-800 dark:text-slate-100 truncate">{title}</div>
          {desc && <div className="text-xs text-slate-500 dark:text-slate-400 truncate mt-0.5">{desc}</div>}
          <div className="flex items-center gap-1.5 text-xs text-slate-400 mt-1 truncate">
            <Globe className="w-3 h-3 shrink-0" />
            <span className="truncate">{url}</span>
          </div>
        </div>
        <ExternalLink className="w-4 h-4 text-slate-400 group-hover:text-blue-500 shrink-0" />
      </a>
    </NodeViewWrapper>
  );
}

export const BookmarkExtension = Node.create({
  name: 'bookmark',
  group: 'block',
  atom: true,
  addAttributes() {
    return {
      url: { default: '' },
      title: { default: '' },
      description: { default: '' },
    };
  },
  parseHTML() {
    return [{ tag: 'div[data-type="bookmark"]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-type': 'bookmark' })];
  },
  addNodeView() {
    return ReactNodeViewRenderer(BookmarkView);
  },
});

function FileBlockView({ node }: NodeViewProps) {
  const { t } = useI18n();
  const url = (node.attrs.url as string) || '';
  const name = (node.attrs.name as string) || t('node.file.defaultName');
  const size = Number(node.attrs.size) || 0;
  const kb = size > 0 ? `${(size / 1024).toFixed(1)} KB` : '';
  const safe = isSafeHref(url);

  if (!safe) {
    return (
      <NodeViewWrapper className="my-2" contentEditable={false}>
        <div className="flex items-center gap-3 rounded-xl border border-slate-200 dark:border-zinc-700 bg-slate-50/70 dark:bg-zinc-800/40 px-3.5 py-2.5 text-slate-400">
          <FileIcon className="w-5 h-5 shrink-0" />
          <div className="min-w-0 flex-1">
            <div className="text-sm font-medium truncate">{name}</div>
            <div className="text-xs">{t('node.file.invalidUrl')}</div>
          </div>
        </div>
      </NodeViewWrapper>
    );
  }

  return (
    <NodeViewWrapper className="my-2">
      <a
        href={url.trim()}
        target="_blank"
        rel="noopener noreferrer"
        contentEditable={false}
        className="flex items-center gap-3 rounded-xl border border-slate-200 dark:border-zinc-700 bg-slate-50/70 dark:bg-zinc-800/40 hover:bg-slate-100 dark:hover:bg-zinc-800 px-3.5 py-2.5 transition"
      >
        <FileIcon className="w-5 h-5 text-blue-500 shrink-0" />
        <div className="min-w-0 flex-1">
          <div className="text-sm font-medium truncate">{name}</div>
          {kb && <div className="text-xs text-slate-400">{kb}</div>}
        </div>
        <span className="text-xs text-blue-600 dark:text-blue-400">{t('common.download')}</span>
      </a>
    </NodeViewWrapper>
  );
}

export const FileBlockExtension = Node.create({
  name: 'fileBlock',
  group: 'block',
  atom: true,
  addAttributes() {
    return {
      url: { default: '' },
      name: { default: '附件' },
      size: { default: 0 },
      mimeType: { default: '' },
    };
  },
  parseHTML() {
    return [{ tag: 'div[data-type="fileBlock"]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-type': 'fileBlock' })];
  },
  addNodeView() {
    return ReactNodeViewRenderer(FileBlockView);
  },
});

export function createInlineDatabaseExtension(
  renderDatabase: (databaseId: string, readonly: boolean) => React.ReactNode,
) {
  return Node.create({
    name: 'inlineDatabase',
    group: 'block',
    atom: true,
    addAttributes() {
      return {
        databaseId: { default: '' },
        title: { default: '内嵌多维数据库' },
      };
    },
    parseHTML() {
      return [{ tag: 'div[data-type="inlineDatabase"]' }];
    },
    renderHTML({ HTMLAttributes }) {
      return ['div', mergeAttributes(HTMLAttributes, { 'data-type': 'inlineDatabase' })];
    },
    addNodeView() {
      return ReactNodeViewRenderer(({ node, editor }: NodeViewProps) => {
        const { t } = useI18n();
        const databaseId = (node.attrs.databaseId as string) || '';
        return (
          <NodeViewWrapper
            className="my-4 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900/50 p-3 overflow-hidden"
            contentEditable={false}
          >
            {databaseId ? (
              renderDatabase(databaseId, !editor.isEditable)
            ) : (
              <div className="text-xs text-slate-400 p-4 text-center flex items-center justify-center gap-2">
                <Sparkles className="w-4 h-4" />
                {t('node.inlineDb.initializing')}
              </div>
            )}
          </NodeViewWrapper>
        );
      });
    },
  });
}
