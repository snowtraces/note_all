import React, { useEffect, useRef } from 'react';
import { useEditor, EditorContent } from '@tiptap/react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';

import './MarkdownEditor.css';
import { getCommonExtensions } from './editor/commonExtensions';
import { searchPluginKey } from './editor/SearchExtension';
import { getMentionToolTitle } from '../constants/mentionTools';

const normalizeCitationText = (value) => String(value || '').toLowerCase().replace(/\s+/g, '').trim();

const citationBigramContainment = (target, name) => {
  const targetRunes = Array.from(target);
  const nameRunes = Array.from(name);
  if (targetRunes.length < 2 || nameRunes.length < 2) return 0;
  const nameBigrams = new Set();
  for (let i = 0; i < nameRunes.length - 1; i++) {
    nameBigrams.add(nameRunes[i] + nameRunes[i + 1]);
  }
  let matched = 0;
  let total = 0;
  for (let i = 0; i < targetRunes.length - 1; i++) {
    total++;
    if (nameBigrams.has(targetRunes[i] + targetRunes[i + 1])) matched++;
  }
  return total ? matched / total : 0;
};

const resolveCitationId = (target, references) => {
  const normalizedTarget = normalizeCitationText(target);
  if (!normalizedTarget || !Array.isArray(references)) return null;
  let bestId = null;
  let bestScore = 0;
  for (const ref of references) {
    const id = ref?.id ?? ref?.ID;
    if (!id) continue;
    const names = [ref.original_name, ref.OriginalName, ref.ai_title, ref.AiTitle]
      .map(normalizeCitationText)
      .filter(Boolean);
    for (const name of names) {
      if (name === normalizedTarget) return id;
      if (Array.from(normalizedTarget).length >= 4 && name.startsWith(normalizedTarget)) {
        return id;
      }
      if (Array.from(normalizedTarget).length >= 4) {
        const score = citationBigramContainment(normalizedTarget, name);
        if (score > bestScore) {
          bestScore = score;
          bestId = id;
        }
      }
    }
  }
  return bestScore >= 0.6 ? bestId : null;
};

const escapeMarkdownLabel = (text) => String(text).replace(/([\\\[\]])/g, '\\$1');

const decorateMentionElements = (container) => {
  if (!container) return;
  container.querySelectorAll('code').forEach(code => {
    if (code.textContent.includes('🛠️')) {
      code.classList.add('tool-mention-chip');
    }
  });
  container.querySelectorAll('a').forEach(a => {
    const href = a.getAttribute('href') || '';
    if (a.textContent.includes('📄') || href.startsWith('/notes/') || href.startsWith('#mention-')) {
      a.classList.add('mention-chip');
      if (href.startsWith('#mention-')) {
        a.classList.add('mention-chip--static');
      }
    }
  });
};

const preprocessContent = (text, references = [], streaming = false) => {
  if (!text) return '';
  // [[tool:xxx]] → 使用中文名称的行内工具徽标，不直接暴露内部命令 ID
  let processed = text.replace(/\[\[tool:([a-zA-Z0-9_]+)\]\]/g, (_, toolId) => `\`🛠️ ${getMentionToolTitle(toolId)}\``);
  // [[note:id|title]] → 可直接打开对应笔记的引用胶囊
  processed = processed.replace(/\[\[note:(\d+)\|(.*?)\]\]/g, '[📄 $2](/notes/$1)');

  // 通用 [[笔记标题]] / [[标题|别名]] → 特殊引用胶囊，不再把原始双方括号直接展示给用户。
  processed = processed.replace(/\[\[([^\[\]]+)\]\]/g, (_, rawInner) => {
    const [targetPart, aliasPart] = String(rawInner).split('|');
    const target = (targetPart || '').trim();
    if (!target) return '';
    const label = (aliasPart || target).trim();
    const safeLabel = escapeMarkdownLabel(label);
    const noteId = resolveCitationId(target, references);
    if (noteId) {
      return `[📄 ${safeLabel}](/notes/${noteId})`;
    }
    return `[📄 ${safeLabel}](#mention-${encodeURIComponent(target)})`;
  });

  // 流式过程中最后一个 [[ 可能尚未闭合，暂不显示半截语法符号。
  if (streaming) {
    processed = processed.replace(/\[\[[^\[\]]*$/, '');
  }
  return processed;
};

const StreamingMarkdownRenderer = React.memo(({ processedContent, className = '' }) => {
  const components = React.useMemo(() => ({
    a: ({ node, href = '', children, ...props }) => {
      if (href.startsWith('/notes/')) {
        const noteId = href.match(/\/notes\/(\d+)/)?.[1];
        return (
          <a
            {...props}
            href={href}
            className="mention-chip"
            onClick={(event) => {
              event.preventDefault();
              event.stopPropagation();
              if (noteId) {
                window.dispatchEvent(new CustomEvent('open-note', { detail: { id: parseInt(noteId, 10) } }));
              }
            }}
          >
            {children}
          </a>
        );
      }
      if (href.startsWith('#mention-')) {
        return <span className="mention-chip mention-chip--static">{children}</span>;
      }
      return <a {...props} href={href} target="_blank" rel="noreferrer">{children}</a>;
    },
  }), []);

  return (
    <div className={`markdown-renderer-wrapper streaming-markdown-wrapper ${className}`}>
      <div className="tiptap-content streaming-markdown-content">
        <ReactMarkdown remarkPlugins={[remarkGfm]} components={components}>
          {processedContent}
        </ReactMarkdown>
      </div>
    </div>
  );
});

const MarkdownRenderer = React.memo(({ content, references = [], streaming = false, className = '', searchQuery = '', activeSearchIndex = 0, onTotalMatchesChange, isRegex = false }) => {
  const processedContent = React.useMemo(
    () => preprocessContent(content, references, streaming),
    [content, references, streaming]
  );
  if (streaming) {
    return <StreamingMarkdownRenderer processedContent={processedContent} className={className} />;
  }
  return (
    <TipTapMarkdownRenderer
      processedContent={processedContent}
      className={className}
      searchQuery={searchQuery}
      activeSearchIndex={activeSearchIndex}
      onTotalMatchesChange={onTotalMatchesChange}
      isRegex={isRegex}
    />
  );
});

const TipTapMarkdownRenderer = React.memo(({ processedContent, className = '', searchQuery = '', activeSearchIndex = 0, onTotalMatchesChange, isRegex = false }) => {
  const containerRef = useRef(null);

  const handleContentClick = (event) => {
    const anchor = event.target.closest?.('a');
    if (!anchor || !containerRef.current?.contains(anchor)) return;
    const href = anchor.getAttribute('href') || '';
    if (href.startsWith('/notes/')) {
      const noteId = href.match(/\/notes\/(\d+)/)?.[1];
      if (noteId) {
        event.preventDefault();
        event.stopPropagation();
        window.dispatchEvent(new CustomEvent('open-note', { detail: { id: parseInt(noteId, 10) } }));
      }
    } else if (href.startsWith('#mention-')) {
      event.preventDefault();
      event.stopPropagation();
    }
  };

  const editor = useEditor({
    editable: false,
    extensions: getCommonExtensions(),
    content: processedContent || '',
    editorProps: {
      attributes: {
        class: 'tiptap-content outline-none',
      },
    },
  });

  useEffect(() => {
    if (editor && processedContent !== undefined) {
       const currentContent = editor.storage.markdown.getMarkdown();
       if (processedContent !== currentContent) {
         queueMicrotask(() => {
           if (editor && !editor.isDestroyed) {
             editor.commands.setContent(processedContent || '', false, {
               parseOptions: { preserveWhitespace: 'full' },
             });
             decorateMentionElements(containerRef.current);
           }
         });
       }
    }
  }, [processedContent, editor]);

  // Sync search state with editor
  useEffect(() => {
    if (editor && !editor.isDestroyed) {
      editor.commands.setSearchTerm(searchQuery);
      editor.commands.setActiveMatchIndex(activeSearchIndex);
      editor.commands.setIsRegex(isRegex);
    }
  }, [searchQuery, activeSearchIndex, isRegex, editor]);

  // Safely extract total matches count after transactions
  useEffect(() => {
    if (!editor || !onTotalMatchesChange) return;
    
    const updateMatches = () => {
      const pluginState = searchPluginKey.getState(editor.state);
      if (pluginState) {
        const decorations = pluginState.find();
        onTotalMatchesChange(decorations.length);
      } else {
        onTotalMatchesChange(0);
      }
    };

    // Initial check
    updateMatches();

    editor.on('transaction', updateMatches);
    return () => {
      editor.off('transaction', updateMatches);
    };
  }, [editor, onTotalMatchesChange]);

  // Scroll active search match into view
  useEffect(() => {
    if (editor && containerRef.current && searchQuery) {
      // Small delay to allow DOM to update decorations
      const timer = setTimeout(() => {
        const activeMatch = containerRef.current.querySelector('.search-match-active');
        if (activeMatch) {
          activeMatch.scrollIntoView({ behavior: 'smooth', block: 'center' });
        }
      }, 50);
      return () => clearTimeout(timer);
    }
  }, [activeSearchIndex, searchQuery, editor]);

  // 对提及（工具/笔记）补充胶囊样式类；点击行为由容器事件委托处理，避免内容重设后失效
  useEffect(() => {
    if (editor && containerRef.current) {
      decorateMentionElements(containerRef.current);
    }
  }, [editor, processedContent]);

  useEffect(() => {
    if (editor && containerRef.current) {
      const container = containerRef.current;
      const updateIds = () => {
        const headings = container.querySelectorAll('h1, h2, h3');
        headings.forEach(h => {
          const text = h.textContent || '';
          const id = text.toLowerCase().trim().replace(/\s+/g, '-').replace(/[^\p{L}\p{N}_-]/gu, '');
          if (h.id !== id) {
            h.id = id;
          }
        });
      };

      const observer = new MutationObserver(() => {
        updateIds();
        decorateMentionElements(container);
      });

      observer.observe(container, { childList: true, subtree: true });

      updateIds();
      decorateMentionElements(container);
      
      const timer = setTimeout(updateIds, 100);

      return () => {
        observer.disconnect();
        clearTimeout(timer);
      };
    }
  }, [editor, processedContent]);

  if (!editor) return null;

  return (
    <div ref={containerRef} onClick={handleContentClick} className={`markdown-renderer-wrapper ${className}`}>
      <EditorContent editor={editor} />
    </div>
  );
});

export default MarkdownRenderer;
