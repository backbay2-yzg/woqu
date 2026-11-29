import React, { useEffect, useRef, useState } from 'react';
import type { Editor } from '@tiptap/react';
import { NodeSelection, TextSelection } from '@tiptap/pm/state';
import { Copy, GripVertical, Link2, Plus, Sparkles, Trash2 } from 'lucide-react';

const BLOCK_DRAG_MIME = 'application/x-woqu-block-pos';
const CONVERTIBLE_BLOCK_TYPES = new Set([
  'paragraph',
  'heading',
  'codeBlock',
  'bulletList',
  'orderedList',
  'taskList',
  'blockquote',
]);

interface DragHandleProps {
  editor: Editor;
  pageId: string;
  containerRef: React.RefObject<HTMLDivElement | null>;
  onAskAI?: (blockText: string, range?: { from: number; to: number }) => void;
}

export const DragHandle: React.FC<DragHandleProps> = ({
  editor,
  pageId,
  containerRef,
  onAskAI,
}) => {
  const [posInfo, setPosInfo] = useState<{
    top: number;
    pmPos: number;
    blockId: string;
    nodeType: string;
    text: string;
  } | null>(null);
  const [dropIndicatorTop, setDropIndicatorTop] = useState<number | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const [copiedLink, setCopiedLink] = useState(false);

  const gutterRef = useRef<HTMLDivElement | null>(null);
  const draggedPosRef = useRef<number | null>(null);
  const hideTimerRef = useRef<number | null>(null);
  const copyTimerRef = useRef<number | null>(null);
  const isHoveringGutterRef = useRef(false);
  const menuOpenRef = useRef(menuOpen);
  menuOpenRef.current = menuOpen;

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    };
  }, []);

  const cancelHide = () => {
    if (hideTimerRef.current !== null) {
      window.clearTimeout(hideTimerRef.current);
      hideTimerRef.current = null;
    }
  };

  const scheduleHide = () => {
    cancelHide();
    hideTimerRef.current = window.setTimeout(() => {
      hideTimerRef.current = null;
      if (!menuOpenRef.current && !isHoveringGutterRef.current) {
        setPosInfo(null);
      }
    }, 220);
  };

  useEffect(() => {
    const container = containerRef.current;
    if (!container || !editor.isEditable) return;

    const resolveTopLevelBlockPos = (el: HTMLElement): number | null => {
      try {
        let matchPos: number | null = null;
        editor.state.doc.forEach((_node, offset) => {
          if (matchPos !== null) return;
          if (editor.view.nodeDOM(offset) === el) {
            matchPos = offset;
          }
        });
        if (matchPos !== null) return matchPos;
        const pmPos = editor.view.posAtDOM(el, 0);
        const resolved = editor.state.doc.resolve(pmPos);
        return resolved.depth >= 1 ? resolved.before(1) : pmPos;
      } catch {
        return null;
      }
    };

    const resolveDropTarget = (clientY: number): { targetPos: number; indicatorTop: number } | null => {
      const pmEl = container.querySelector('.ProseMirror') as HTMLElement | null;
      if (!pmEl) return null;
      const children = Array.from(pmEl.children) as HTMLElement[];
      if (children.length === 0) return null;

      const containerRect = container.getBoundingClientRect();
      let chosen = children[children.length - 1];
      let placeBefore = false;

      for (const ch of children) {
        const r = ch.getBoundingClientRect();
        if (clientY <= r.top + r.height / 2) {
          chosen = ch;
          placeBefore = true;
          break;
        }
      }

      try {
        const r = chosen.getBoundingClientRect();
        const topPos = resolveTopLevelBlockPos(chosen);
        if (topPos === null) return null;
        const node = editor.state.doc.nodeAt(topPos);
        if (!node) return null;

        const targetPos = placeBefore ? topPos : topPos + node.nodeSize;
        const indicatorTop = (placeBefore ? r.top : r.bottom) - containerRect.top;
        return { targetPos, indicatorTop };
      } catch {
        return null;
      }
    };

    const isBlockDragEvent = (e: DragEvent) =>
      draggedPosRef.current !== null || Boolean(e.dataTransfer?.types?.includes(BLOCK_DRAG_MIME));

    let moveRafId: number | null = null;
    let lastMoveEvent: MouseEvent | null = null;

    const processMouseMove = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      if (target && target.closest('[data-block-gutter="true"]')) return;
      if (draggedPosRef.current !== null || menuOpenRef.current || editor.isDestroyed || !editor.isEditable) {
        return;
      }

      cancelHide();

      const pmEl = container.querySelector('.ProseMirror') as HTMLElement | null;
      if (!pmEl) return;

      const children = Array.from(pmEl.children) as HTMLElement[];
      const containerRect = container.getBoundingClientRect();

      let matched: HTMLElement | null = null;
      for (const ch of children) {
        const r = ch.getBoundingClientRect();
        if (e.clientY >= r.top - 4 && e.clientY <= r.bottom + 4) {
          matched = ch;
          break;
        }
      }

      if (!matched) {
        return;
      }

      try {
        const topPos = resolveTopLevelBlockPos(matched);
        if (topPos === null) return;
        const node = editor.state.doc.nodeAt(topPos);
        if (!node) return;
        const r = matched.getBoundingClientRect();
        setPosInfo({
          top: r.top - containerRect.top + 3,
          pmPos: topPos,
          blockId: (node.attrs?.blockId as string) || '',
          nodeType: node.type.name,
          text: matched.innerText || '',
        });
      } catch {
        // ignore transient DOM sync
      }
    };

    const handleMouseMove = (e: MouseEvent) => {
      lastMoveEvent = e;
      if (moveRafId !== null) return;
      moveRafId = window.requestAnimationFrame(() => {
        moveRafId = null;
        if (lastMoveEvent) {
          const evt = lastMoveEvent;
          lastMoveEvent = null;
          processMouseMove(evt);
        }
      });
    };

    const handleMouseLeave = (e: MouseEvent) => {
      if (menuOpenRef.current) return;
      const related = e.relatedTarget as HTMLElement | null;
      if (related && related.closest('[data-block-gutter="true"]')) return;
      scheduleHide();
    };

    const handleDragOverCapture = (e: DragEvent) => {
      if (!isBlockDragEvent(e) || editor.isDestroyed) return;
      e.preventDefault();
      e.stopPropagation();
      if (e.dataTransfer) {
        e.dataTransfer.dropEffect = 'move';
      }
      const resolved = resolveDropTarget(e.clientY);
      setDropIndicatorTop(resolved ? resolved.indicatorTop : null);
    };

    const handleDragLeaveCapture = (e: DragEvent) => {
      if (!isBlockDragEvent(e)) return;
      const related = e.relatedTarget as Node | null;
      if (!related || !container.contains(related)) {
        setDropIndicatorTop(null);
      }
    };

    const handleDropCapture = (e: DragEvent) => {
      if (!isBlockDragEvent(e)) return;
      e.preventDefault();
      e.stopPropagation();

      let fromPos = draggedPosRef.current;
      if (fromPos === null) {
        const raw = e.dataTransfer?.getData(BLOCK_DRAG_MIME);
        if (raw) {
          const parsed = Number(raw);
          if (!Number.isNaN(parsed)) fromPos = parsed;
        }
      }
      draggedPosRef.current = null;
      setDropIndicatorTop(null);

      if (fromPos === null || editor.isDestroyed) return;
      const resolved = resolveDropTarget(e.clientY);
      if (!resolved) return;

      try {
        const { state, dispatch } = editor.view;
        const node = state.doc.nodeAt(fromPos);
        if (!node) return;
        const fromEnd = fromPos + node.nodeSize;
        const { targetPos } = resolved;
        if (targetPos >= fromPos && targetPos <= fromEnd) return;

        let tr = state.tr;
        if (targetPos > fromEnd) {
          tr = tr.insert(targetPos, node);
          tr = tr.delete(fromPos, fromEnd);
        } else {
          tr = tr.delete(fromPos, fromEnd);
          tr = tr.insert(targetPos, node);
        }
        dispatch(tr);
        setPosInfo(null);
      } catch {
        // ignore invalid drop
      }
    };

    container.addEventListener('mousemove', handleMouseMove);
    container.addEventListener('mouseleave', handleMouseLeave);
    container.addEventListener('dragover', handleDragOverCapture, true);
    container.addEventListener('dragleave', handleDragLeaveCapture, true);
    container.addEventListener('drop', handleDropCapture, true);
    return () => {
      if (moveRafId !== null) window.cancelAnimationFrame(moveRafId);
      cancelHide();
      container.removeEventListener('mousemove', handleMouseMove);
      container.removeEventListener('mouseleave', handleMouseLeave);
      container.removeEventListener('dragover', handleDragOverCapture, true);
      container.removeEventListener('dragleave', handleDragLeaveCapture, true);
      container.removeEventListener('drop', handleDropCapture, true);
    };
  }, [editor, containerRef]);

  useEffect(() => {
    if (!menuOpen) return;
    const handleOutsideMouseDown = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      if (target && target.closest('[data-block-gutter="true"]')) return;
      setMenuOpen(false);
    };
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', handleOutsideMouseDown);
    document.addEventListener('keydown', handleEscape);
    return () => {
      document.removeEventListener('mousedown', handleOutsideMouseDown);
      document.removeEventListener('keydown', handleEscape);
    };
  }, [menuOpen]);

  if (!editor.isEditable) return null;

  const liveClientTop = gutterRef.current?.getBoundingClientRect().top;
  const openUpward =
    typeof window !== 'undefined' && typeof liveClientTop === 'number'
      ? window.innerHeight - liveClientTop < 320
      : false;

  const getSafeBlockNode = () => {
    if (!posInfo || editor.isDestroyed) return null;
    if (posInfo.pmPos < 0 || posInfo.pmPos >= editor.state.doc.content.size) return null;
    return editor.state.doc.nodeAt(posInfo.pmPos);
  };

  const insertBlockBelow = () => {
    const node = getSafeBlockNode();
    if (!posInfo || !node) return;
    const insertAt = posInfo.pmPos + node.nodeSize;
    editor
      .chain()
      .focus()
      .insertContentAt(insertAt, { type: 'paragraph', content: [{ type: 'text', text: '/' }] })
      .run();
    setMenuOpen(false);
  };

  const duplicateBlock = () => {
    const node = getSafeBlockNode();
    if (!posInfo || !node) return;
    const json = node.toJSON();
    if (json.attrs) delete json.attrs.blockId;
    editor.chain().focus().insertContentAt(posInfo.pmPos + node.nodeSize, json).run();
    setMenuOpen(false);
  };

  const deleteBlock = () => {
    const node = getSafeBlockNode();
    if (!posInfo || !node) return;
    editor
      .chain()
      .focus()
      .deleteRange({ from: posInfo.pmPos, to: posInfo.pmPos + node.nodeSize })
      .run();
    setMenuOpen(false);
    setPosInfo(null);
  };

  const copyBlockLink = () => {
    if (!posInfo) return;
    const anchor = posInfo.blockId ? `#block-${posInfo.blockId}` : '';
    const url = `${window.location.origin}/p/${pageId}${anchor}`;
    navigator.clipboard?.writeText(url)?.catch(() => {});
    setCopiedLink(true);
    if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    copyTimerRef.current = window.setTimeout(() => {
      copyTimerRef.current = null;
      setCopiedLink(false);
      setMenuOpen(false);
    }, 800);
  };

  const convertBlock = (kind: 'paragraph' | 'h1' | 'h2' | 'h3' | 'bullet' | 'todo') => {
    const node = getSafeBlockNode();
    if (!posInfo || !node) return;
    try {
      const { doc } = editor.state;
      const tr = editor.state.tr;
      if (node.content.size > 0) {
        const $from = doc.resolve(posInfo.pmPos + 1);
        const $to = doc.resolve(posInfo.pmPos + node.nodeSize - 1);
        tr.setSelection(TextSelection.between($from, $to));
      } else {
        tr.setSelection(NodeSelection.create(doc, posInfo.pmPos));
      }
      editor.view.dispatch(tr);
      const chain = editor.chain().focus();
      if (kind === 'paragraph') chain.setParagraph().run();
      else if (kind === 'h1') chain.setHeading({ level: 1 }).run();
      else if (kind === 'h2') chain.setHeading({ level: 2 }).run();
      else if (kind === 'h3') chain.setHeading({ level: 3 }).run();
      else if (kind === 'bullet') chain.toggleBulletList().run();
      else if (kind === 'todo') chain.toggleTaskList().run();
    } catch {
      // ignore unsupported conversion
    }
    setMenuOpen(false);
  };

  return (
    <>
      {dropIndicatorTop !== null && (
        <div
          aria-hidden="true"
          style={{ top: dropIndicatorTop }}
          className="no-print pointer-events-none absolute left-0 right-0 h-0.5 bg-blue-500 rounded-full z-30 shadow-[0_0_0_1px_rgba(59,130,246,0.25)]"
        >
          <span className="absolute -left-1 -top-[3px] w-2 h-2 rounded-full bg-blue-500" />
        </div>
      )}

      {posInfo && (
        <div
          ref={gutterRef}
          data-block-gutter="true"
          style={{ top: posInfo.top }}
          onMouseEnter={() => {
            isHoveringGutterRef.current = true;
            cancelHide();
          }}
          onMouseLeave={(e) => {
            isHoveringGutterRef.current = false;
            if (menuOpenRef.current) return;
            const related = e.relatedTarget as HTMLElement | null;
            if (related && related.closest('.woqu-editor')) return;
            scheduleHide();
          }}
          className="no-print hidden md:flex items-center justify-end gap-0.5 absolute -left-13 w-13 pr-1.5 py-1 -mt-1 z-20 select-none"
        >
          <button
            type="button"
            onClick={insertBlockBelow}
            title="在下方插入块 (支持 / 命令)"
            className="w-5 h-5 rounded flex items-center justify-center text-slate-400 hover:text-slate-700 dark:hover:text-zinc-200 hover:bg-slate-100 dark:hover:bg-zinc-800 transition"
          >
            <Plus className="w-3.5 h-3.5" />
          </button>

          <div className="relative">
            <button
              type="button"
              draggable
              onDragStart={(e) => {
                draggedPosRef.current = posInfo.pmPos;
                setMenuOpen(false);
                cancelHide();
                e.dataTransfer.effectAllowed = 'move';
                e.dataTransfer.setData(BLOCK_DRAG_MIME, String(posInfo.pmPos));
                try {
                  const blockDom = editor.view.nodeDOM(posInfo.pmPos);
                  if (blockDom instanceof HTMLElement) {
                    e.dataTransfer.setDragImage(blockDom, 20, 12);
                  }
                } catch {
                  // ignore drag image failure
                }
              }}
              onDragEnd={() => {
                draggedPosRef.current = null;
                setDropIndicatorTop(null);
              }}
              onClick={() => setMenuOpen((v) => !v)}
              title="拖拽排序或点击打开块操作菜单"
              className="w-5 h-5 rounded flex items-center justify-center text-slate-400 hover:text-slate-700 dark:hover:text-zinc-200 hover:bg-slate-100 dark:hover:bg-zinc-800 cursor-grab active:cursor-grabbing transition"
            >
              <GripVertical className="w-3.5 h-3.5" />
            </button>

            {menuOpen && (
              <div
                className={`absolute left-0 ${openUpward ? 'bottom-6' : 'top-6'} z-40 w-48 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl p-1.5 text-xs space-y-0.5`}
              >
                {CONVERTIBLE_BLOCK_TYPES.has(posInfo.nodeType) && (
                  <>
                    <div className="px-2 py-1 text-[10px] font-semibold text-slate-400">转换为</div>
                    <div className="grid grid-cols-3 gap-1 px-1 pb-1.5 border-b border-slate-100 dark:border-zinc-800">
                      {[
                        { k: 'paragraph' as const, l: '正文' },
                        { k: 'h1' as const, l: 'H1' },
                        { k: 'h2' as const, l: 'H2' },
                        { k: 'h3' as const, l: 'H3' },
                        { k: 'bullet' as const, l: '列表' },
                        { k: 'todo' as const, l: '待办' },
                      ].map((b) => (
                        <button
                          key={b.k}
                          type="button"
                          onClick={() => convertBlock(b.k)}
                          className="px-1.5 py-1 rounded hover:bg-slate-100 dark:hover:bg-zinc-800 text-center font-medium"
                        >
                          {b.l}
                        </button>
                      ))}
                    </div>
                  </>
                )}
                {onAskAI && posInfo.text.trim() && (
                  <button
                    type="button"
                    onClick={() => {
                      const node = getSafeBlockNode();
                      const range = node
                        ? { from: posInfo.pmPos, to: posInfo.pmPos + node.nodeSize }
                        : undefined;
                      onAskAI(posInfo.text, range);
                      setMenuOpen(false);
                    }}
                    className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg hover:bg-purple-50 dark:hover:bg-purple-950/40 text-purple-600 dark:text-purple-300"
                  >
                    <Sparkles className="w-3.5 h-3.5" />
                    <span>让 AI 优化该块</span>
                  </button>
                )}
                <button
                  type="button"
                  onClick={duplicateBlock}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800"
                >
                  <Copy className="w-3.5 h-3.5" />
                  <span>复制块</span>
                </button>
                <button
                  type="button"
                  onClick={copyBlockLink}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800"
                >
                  <Link2 className="w-3.5 h-3.5" />
                  <span>{copiedLink ? '已复制链接！' : '复制块锚点链接'}</span>
                </button>
                <button
                  type="button"
                  onClick={deleteBlock}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg hover:bg-rose-50 dark:hover:bg-rose-950/40 text-rose-600"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                  <span>删除块</span>
                </button>
              </div>
            )}
          </div>
        </div>
      )}
    </>
  );
};
