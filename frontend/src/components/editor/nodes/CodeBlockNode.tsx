import { useEffect, useRef, useState } from 'react';
import { NodeViewContent, NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react';
import CodeBlockLowlight from '@tiptap/extension-code-block-lowlight';
import { common, createLowlight } from 'lowlight';
import { Check, Code2, Copy, Eye } from 'lucide-react';
import { useI18n } from '@/lib/i18n';
import { MermaidPreview } from './MermaidNode';

const lowlight = createLowlight(common);

const CODE_LANGUAGES = [
  { value: '', label: 'Auto / Plain' },
  { value: 'mermaid', label: 'Mermaid' },
  { value: 'typescript', label: 'TypeScript' },
  { value: 'javascript', label: 'JavaScript' },
  { value: 'go', label: 'Go' },
  { value: 'python', label: 'Python' },
  { value: 'sql', label: 'SQL' },
  { value: 'json', label: 'JSON' },
  { value: 'bash', label: 'Shell / Bash' },
  { value: 'css', label: 'CSS' },
  { value: 'html', label: 'HTML' },
  { value: 'markdown', label: 'Markdown' },
];

function CodeBlockView({ node, updateAttributes, editor }: NodeViewProps) {
  const { t } = useI18n();
  const language = (node.attrs.language as string) || '';
  const codeText = node.textContent;
  const [copied, setCopied] = useState(false);
  const [showMermaidCode, setShowMermaidCode] = useState(false);
  const copyTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    };
  }, []);

  const copyCode = () => {
    navigator.clipboard?.writeText(codeText)?.catch(() => {});
    setCopied(true);
    if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    copyTimerRef.current = window.setTimeout(() => {
      copyTimerRef.current = null;
      setCopied(false);
    }, 1500);
  };

  return (
    <NodeViewWrapper className="my-3 rounded-xl overflow-hidden border border-slate-200 dark:border-zinc-700 bg-[#1e2430] text-slate-100">
      <div
        className="flex items-center justify-between px-3 py-1.5 bg-[#151a23] text-xs text-slate-400 border-b border-slate-700/60"
        contentEditable={false}
      >
        <select
          value={language}
          disabled={!editor.isEditable}
          onChange={(e) => updateAttributes({ language: e.target.value })}
          className="bg-transparent text-slate-300 outline-none cursor-pointer"
        >
          {CODE_LANGUAGES.map((l) => (
            <option key={l.value} value={l.value} className="bg-zinc-900 text-slate-100">
              {l.label}
            </option>
          ))}
        </select>

        <div className="flex items-center gap-2">
          {language === 'mermaid' && (
            <button
              type="button"
              onClick={() => setShowMermaidCode((v) => !v)}
              className="flex items-center gap-1 px-2 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
            >
              {showMermaidCode ? <Eye className="w-3 h-3" /> : <Code2 className="w-3 h-3" />}
              {showMermaidCode ? t('node.code.viewDiagram') : t('node.code.editSource')}
            </button>
          )}
          <button
            type="button"
            onClick={copyCode}
            className="flex items-center gap-1 px-2 py-0.5 rounded hover:bg-slate-800 text-slate-300"
          >
            {copied ? <Check className="w-3 h-3 text-emerald-400" /> : <Copy className="w-3 h-3" />}
            {copied ? t('common.copied') : t('common.copy')}
          </button>
        </div>
      </div>

      {language === 'mermaid' && !showMermaidCode && (
        <MermaidPreview
          codeText={codeText}
          editable={editor.isEditable}
          onRequestEdit={() => setShowMermaidCode(true)}
        />
      )}

      <pre className={language === 'mermaid' && !showMermaidCode ? 'hidden' : 'p-3.5 m-0 text-sm overflow-x-auto'}>
        <NodeViewContent as="code" />
      </pre>
    </NodeViewWrapper>
  );
}

export const CustomCodeBlockExtension = CodeBlockLowlight.extend({
  addNodeView() {
    return ReactNodeViewRenderer(CodeBlockView);
  },
}).configure({ lowlight });
