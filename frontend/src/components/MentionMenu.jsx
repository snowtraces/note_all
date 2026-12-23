import React, { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Search, FileText, Zap, BrainCircuit, Box, PenTool, Info } from 'lucide-react';
import { searchNotes } from '../api/noteApi';
import { MENTION_TOOLS } from '../constants/mentionTools';

const TOOL_ICONS = {
  search: Search,
  summarize: Box,
  save_note: Zap,
  compare: FileText,
  generate: PenTool,
  analyze: BrainCircuit,
};

const MentionMenu = ({
  anchorRef,
  onSelect,
  onClose,
  triggerChar,
  searchText,
}) => {
  const [items, setItems] = useState([]);
  const [loading, setLoading] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const [placement, setPlacement] = useState(null);
  const menuRef = useRef(null);

  // 静态工具过滤
  useEffect(() => {
    setActiveIndex(0);
    if (triggerChar === '/') {
      const keyword = (searchText || '').toLowerCase();
      setLoading(false);
      setItems(MENTION_TOOLS.filter(tool => (
        tool.id.includes(keyword) || tool.title.includes(searchText || '')
      )));
      return undefined;
    }

    if (triggerChar !== '@') {
      setItems([]);
      setLoading(false);
      return undefined;
    }

    let cancelled = false;
    // 查询已变化：立即移除旧候选，等待新查询返回，避免防抖/网络窗口内回车选到旧条目。
    setItems([]);
    setLoading(true);
    const timer = setTimeout(async () => {
      try {
        const results = await searchNotes(searchText || '');
        if (cancelled) return;
        setItems((results.data || []).slice(0, 10).map(note => ({
          id: note.id,
          title: note.ai_title || note.original_name,
          desc: note.ai_summary || '查看详情',
          icon: FileText,
          raw: note,
        })));
      } catch (error) {
        if (!cancelled) {
          console.error(error);
          setItems([]);
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    }, 120);

    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [triggerChar, searchText]);

  const updatePlacement = useCallback(() => {
    const anchor = anchorRef?.current;
    if (!anchor) return;
    const rect = anchor.getBoundingClientRect();
    const viewportWidth = window.innerWidth;
    const viewportHeight = window.innerHeight;
    const width = Math.min(Math.max(rect.width, 280), 560);
    const left = Math.max(12, Math.min(rect.left, viewportWidth - width - 12));
    const spaceAbove = rect.top - 16;
    const spaceBelow = viewportHeight - rect.bottom - 16;
    const placeAbove = spaceAbove >= 220 || spaceAbove >= spaceBelow;
    const maxHeight = Math.max(180, Math.min(360, (placeAbove ? spaceAbove : spaceBelow) - 8));

    if (placeAbove) {
      setPlacement({
        left,
        width,
        bottom: viewportHeight - rect.top + 8,
        maxHeight,
      });
    } else {
      setPlacement({
        left,
        width,
        top: rect.bottom + 8,
        maxHeight,
      });
    }
  }, [anchorRef]);

  useEffect(() => {
    updatePlacement();
    window.addEventListener('resize', updatePlacement);
    window.addEventListener('scroll', updatePlacement, true);
    return () => {
      window.removeEventListener('resize', updatePlacement);
      window.removeEventListener('scroll', updatePlacement, true);
    };
  }, [updatePlacement, items.length, loading, triggerChar]);

  useEffect(() => {
    const handlePointerDown = (event) => {
      if (menuRef.current?.contains(event.target)) return;
      if (anchorRef?.current?.contains(event.target)) return;
      onClose();
    };
    document.addEventListener('pointerdown', handlePointerDown, true);
    return () => document.removeEventListener('pointerdown', handlePointerDown, true);
  }, [anchorRef, onClose]);

  useEffect(() => {
    const handleKeyDown = (e) => {
      // 中文输入法组词期间的回车/Tab 用于确认候选词，不能拿去选择工具或笔记。
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        if (items.length > 0) setActiveIndex(prev => (prev + 1) % items.length);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        if (items.length > 0) setActiveIndex(prev => (prev - 1 + items.length) % items.length);
      } else if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        e.stopPropagation();
        if (loading) return;
        if (items.length > 0) {
          onSelect(items[Math.min(activeIndex, items.length - 1)]);
        }
      } else if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };

    window.addEventListener('keydown', handleKeyDown, true);
    return () => window.removeEventListener('keydown', handleKeyDown, true);
  }, [items, activeIndex, loading, onSelect, onClose]);

  if (!placement) return null;

  return createPortal(
    <div
      ref={menuRef}
      role="listbox"
      aria-label={triggerChar === '/' ? '可用工具' : '知识库联想'}
      data-placement={placement.bottom !== undefined ? 'top' : 'bottom'}
      className="mention-menu chat-composer-input fixed z-[1000] flex flex-col overflow-hidden rounded-2xl"
      style={{
        left: `${placement.left}px`,
        width: `${placement.width}px`,
        ...(placement.bottom !== undefined ? { bottom: `${placement.bottom}px` } : { top: `${placement.top}px` }),
        maxHeight: `${placement.maxHeight}px`,
      }}
    >
      <div className="flex shrink-0 items-center justify-between border-b border-borderSubtle bg-bgSubtle/40 px-4 py-2.5">
        <span className="text-xs font-bold tracking-wide text-primeAccent">
          {triggerChar === '/' ? '可用工具' : '知识库联想'}
        </span>
        {loading && (
          <span className="flex items-center gap-1.5 text-xs text-textTertiary">
            <span className="h-3 w-3 animate-spin rounded-full border-2 border-primeAccent/20 border-t-primeAccent" />
            搜索中
          </span>
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto custom-scrollbar p-1.5">
        {items.length === 0 && loading ? (
          <div className="px-3 py-6 text-center text-xs text-textTertiary">
            正在查找相关笔记…
          </div>
        ) : items.length === 0 ? (
          <div className="px-3 py-6 text-center text-xs text-textTertiary">
            没有匹配结果
          </div>
        ) : items.map((item, idx) => {
          const Icon = item.icon || TOOL_ICONS[item.id] || Search;
          const isActive = idx === activeIndex;
          return (
            <button
              type="button"
              key={`${triggerChar}-${item.id}`}
              role="option"
              aria-selected={isActive}
              onClick={() => onSelect(item)}
              onMouseEnter={() => setActiveIndex(idx)}
              className={`flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left transition-all duration-200 active:scale-[0.99] ${
                isActive
                  ? 'bg-primeAccent/10 text-primeAccent'
                  : 'text-textSecondary hover:bg-bgHover hover:text-textPrimary'
              }`}
            >
              <span className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border transition-colors ${
                isActive
                  ? 'border-primeAccent/30 bg-primeAccent/15'
                  : 'border-borderSubtle bg-bgSubtle text-textTertiary'
              }`}>
                <Icon size={15} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="flex items-center gap-2">
                  <span className="truncate text-sm font-semibold">
                    {triggerChar === '/' ? item.title : `@${item.title}`}
                  </span>
                  {triggerChar === '/' && (
                    <span className="shrink-0 font-mono text-xs text-textTertiary">/{item.id}</span>
                  )}
                </span>
                <span className="mt-0.5 block truncate text-xs text-textTertiary">
                  {item.desc}
                </span>
              </span>
            </button>
          );
        })}
      </div>

      <div className="flex shrink-0 items-center gap-1.5 border-t border-borderSubtle bg-bgSubtle/40 px-4 py-2 text-xs text-textTertiary">
        <Info size={12} />
        <span>↑↓ 选择 · Enter 确认 · Esc 关闭</span>
      </div>
    </div>,
    document.body
  );
};

export default MentionMenu;
