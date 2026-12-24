import {
  Beaker,
  BookOpen,
  Check,
  CheckCircle2,
  ChevronDown,
  Files,
  MessageSquare,
  Network,
  Plus,
  RefreshCcw,
  Search,
  Tag,
  Trash2,
  UploadCloud,
  X,
  Zap
} from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { generateImage } from '../api/imageGenApi';
import { deleteChatSession, getChatSessions, getTags, getWikiList } from '../api/noteApi';
import { getAllWikiEntities } from '../api/wikiApi';
import { useTheme } from '../context/ThemeContext';

export default function Sidebar({
  searchOnlyWiki,
  setSearchOnlyWiki,
  viewMode,
  setViewMode,
  showTrash,
  setShowTrash,
  query,
  setQuery,
  handleSearch,
  loading,
  results,
  total,
  hasMore,
  handleLoadMore,
  selectedItem,
  setSelectedItem,
  uploading,
  handleUpload,
  handleTextSubmit,
  handleAskAI,
  loadChatSession,
  currentSessionId,
  askLoading,
  setShowSettings,
  labBasket,
  toggleLabItem,
  labPrompt,
  setLabPrompt,
  labGenerating,
  labWikiMode,
  setLabWikiMode,
  labSelectedWikiId,
  setLabSelectedWikiId,
  labArchiveChecked,
  setLabArchiveChecked,
  handleLabSynthesize
}) {
  const { mode } = useTheme();
  const isLight = mode === 'light';

  const [chatSessions, setChatSessions] = useState([]);
  const [sessionLoading, setSessionLoading] = useState(false);
  const [confirmingId, setConfirmingId] = useState(null);



  // 实验室 Wiki 列表与检索状态
  const [wikiList, setWikiList] = useState([]);
  const [wikiSearchQuery, setWikiSearchQuery] = useState('');
  const [wikiLoading, setWikiLoading] = useState(false);

  const [showWikiDropdown, setShowWikiDropdown] = useState(false);
  const wikiDropdownRef = useRef(null);

  useEffect(() => {
    const handleClickOutside = (event) => {
      if (wikiDropdownRef.current && !wikiDropdownRef.current.contains(event.target)) {
        setShowWikiDropdown(false);
      }
    };
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, []);

  const displayedResults = results;

  const selectedWikiItem = wikiList.find(w => w.id.toString() === labSelectedWikiId);

  useEffect(() => {
    if (viewMode === 'lab' && labWikiMode === 'append') {
      setWikiLoading(true);
      getWikiList()
        .then(list => {
          setWikiList(list);
          if (list.length > 0 && !labSelectedWikiId) {
            setLabSelectedWikiId(list[0].id.toString());
          }
        })
        .catch(console.error)
        .finally(() => setWikiLoading(false));
    }
  }, [viewMode, labWikiMode]);

  // 根据搜索关键字过滤已有的 Wiki
  const filteredWikis = wikiList.filter(w => {
    const q = wikiSearchQuery.toLowerCase().trim();
    if (!q) return true;
    return (
      (w.original_name && w.original_name.toLowerCase().includes(q)) ||
      (w.ai_summary && w.ai_summary.toLowerCase().includes(q)) ||
      w.id.toString().includes(q)
    );
  });

  // 百科词条列表状态
  const [wikiEntitiesList, setWikiEntitiesList] = useState([]);
  const [wikiEntitiesLoading, setWikiEntitiesLoading] = useState(false);

  useEffect(() => {
    const fetchWikis = () => {
      if (viewMode === 'wiki') {
        setWikiEntitiesLoading(true);
        getAllWikiEntities()
          .then(data => setWikiEntitiesList(data))
          .catch(console.error)
          .finally(() => setWikiEntitiesLoading(false));
      }
    };

    fetchWikis();

    window.addEventListener('WIKI_LIST_REFRESH', fetchWikis);
    return () => window.removeEventListener('WIKI_LIST_REFRESH', fetchWikis);
  }, [viewMode]);

  const filteredWikiEntities = wikiEntitiesList.filter(w => {
    const q = query.toLowerCase().trim();
    if (!q) return true;
    return (w.name && w.name.toLowerCase().includes(q)) || (w.summary && w.summary.toLowerCase().includes(q));
  });

  const fileInputRef = useRef(null);
  const dropdownRef = useRef(null);
  const textareaRef = useRef(null);
  const sidebarRef = useRef(null);

  // 新增文档状态
  const [textSubmitting, setTextSubmitting] = useState(false);

  // 实验室视图卡片悬浮状态
  const [hoveredNote, setHoveredNote] = useState(null);
  const [hoveredPos, setHoveredPos] = useState({ top: 0, sidebarRight: 0 });

  // 标签联想状态
  const [allTags, setAllTags] = useState([]);
  const [tagsFetched, setTagsFetched] = useState(false);
  const [showTagDrop, setShowTagDrop] = useState(false);

  // 过滤后展示的标签
  const filterStr = query.startsWith('#') ? query.slice(1).toLowerCase() : '';
  const filteredTags = allTags.filter(t =>
    filterStr === '' || t.tag.toLowerCase().includes(filterStr)
  );

  const [activeIndex, setActiveIndex] = useState(-1);

  // 观察无限滚动的 ref
  const loadMoreRef = useRef(null);
  
  useEffect(() => {
    if (!hasMore || loading) return;
    
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries[0].isIntersecting) {
          handleLoadMore();
        }
      },
      { root: null, rootMargin: '100px', threshold: 0.1 }
    );
    
    if (loadMoreRef.current) {
      observer.observe(loadMoreRef.current);
    }
    
    return () => observer.disconnect();
  }, [hasMore, loading, handleLoadMore]);
  useEffect(() => { setActiveIndex(-1); }, [query]);

  // 拉取标签
  useEffect(() => {
    if (query.startsWith('#') && !showTrash) {
      setShowTagDrop(true);
      if (!tagsFetched) {
        getTags().then(data => {
          setAllTags(data);
          setTagsFetched(true);
        }).catch(console.error);
      }
    } else {
      setShowTagDrop(false);
    }
  }, [query, showTrash]);

  // 拉取对话历史
  const loadSessions = async () => {
    setSessionLoading(true);
    try {
      const data = await getChatSessions();
      setChatSessions(data);
    } catch (e) {
      console.error(e);
    }
    setSessionLoading(false);
  };

  useEffect(() => {
    if (viewMode === 'chats') {
      loadSessions();
    }
  }, [viewMode]);

  const handleDeleteSession = (id) => {
    // 如果还没进入确认状态，则先标记为确认中
    if (confirmingId !== id) {
      setConfirmingId(id);
      // 3秒后自动取消确认状态
      setTimeout(() => setConfirmingId(prev => prev === id ? null : prev), 3000);
      return;
    }

    // 第二次点击，执行删除
    console.log("Confirmed. Calling deleteChatSession API for:", id);
    setConfirmingId(null);

    (async () => {
      try {
        await deleteChatSession(id);
        console.log("Delete API success");
        setChatSessions(prev => prev.filter(s => s.id != id));
        if (currentSessionId == id) {
          loadChatSession(null);
        }
      } catch (e) {
        console.error(e);
        alert("删除失败: " + e.message);
      }
    })();
  };

  const selectTag = useCallback((tag) => {
    const newQuery = `#${tag}`;
    setQuery(newQuery);
    setShowTagDrop(false);
    handleSearch(newQuery);
  }, [setQuery, handleSearch]);

  return (
    <div
      ref={sidebarRef}
      className="relative z-50 flex h-full w-full flex-col border-r border-borderSubtle bg-transparent transition-all"
      onMouseLeave={() => setHoveredNote(null)}
    >
      {/* Header 区 */}
      <div className="relative shrink-0 border-b border-borderSubtle px-4 pb-3 pt-3">


        <div className="mb-2 flex h-auto items-center justify-between md:h-8">
          <h1 className={`text-lg md:text-xl font-extrabold tracking-tight transition-colors leading-none ${showTrash ? 'text-red-500/80' : 'text-textPrimary'}`}>
            {showTrash ? 'Trash ' : (viewMode === 'chats' ? 'Chat ' : viewMode === 'graph' ? 'Graph ' : viewMode === 'lab' ? 'Lab ' : viewMode === 'image_gen' ? 'Image ' : viewMode === 'wiki' ? 'Wiki ' : 'Note ')}
            <span className={showTrash ? 'text-red-400' : 'text-primeAccent'}>
              {showTrash ? 'Bin' : (viewMode === 'chats' ? 'History' : viewMode === 'graph' ? 'Matrix' : viewMode === 'lab' ? 'Space' : viewMode === 'image_gen' ? 'Studio' : viewMode === 'wiki' ? 'Entities' : 'All')}
            </span>
          </h1>

          {/* Item Count or Status */}
          <div className="flex items-center gap-2">
            <span className="text-[12px] text-textTertiary">
              {total || displayedResults.length} 条
            </span>
          </div>
        </div>

        {/* 搜素框 */}
        {(viewMode === 'notes' || viewMode === 'wiki') && (
          <div className="relative w-full group" ref={dropdownRef}>
            <div className="absolute inset-y-0 left-3 flex items-center pointer-events-none">
              {query.startsWith('#') && !showTrash
                ? <Tag size={14} className="text-primeAccent transition-colors" />
                : <Search size={14} className="text-primeAccent/50 group-focus-within:text-primeAccent transition-colors" />
              }
            </div>
            <input
              type="text"
              value={query}
              disabled={showTrash}
              autoComplete="off"
              spellCheck="false"
              autoCorrect="off"
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (showTagDrop && filteredTags.length > 0) {
                  if (e.key === 'ArrowDown') { e.preventDefault(); setActiveIndex(i => Math.min(i + 1, filteredTags.length - 1)); return; }
                  if (e.key === 'ArrowUp') { e.preventDefault(); setActiveIndex(i => Math.max(i - 1, 0)); return; }
                  if (e.key === 'Enter' && !e.nativeEvent.isComposing && activeIndex >= 0) { e.preventDefault(); selectTag(filteredTags[activeIndex].tag); return; }
                }
                if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                  if (query.startsWith('?')) { handleAskAI(query.slice(1).trim() || query); return; }
                  handleSearch(query);
                }
                if (e.key === 'Escape') setShowTagDrop(false);
              }}
              placeholder={showTrash ? "回收站不支持搜索" : "搜索... 输入 #标签 或 ?提问"}
              className={`w-full bg-sidebar/50 hover:bg-sidebar border py-2 pl-9 pr-[86px] text-[13px] rounded-lg shadow-sm border-borderSubtle focus:border-primeAccent/50 text-textPrimary placeholder-textMuted outline-none focus:outline-none focus:ring-0 focus:ring-offset-0 transition-colors duration-200 ${showTrash ? 'opacity-50' : ''}`}
            />
            {/* Wiki 专属仅查询选项：根据 query 是否为空优雅进行右侧避让 */}
            {!showTrash && viewMode === 'notes' && (
              <button
                type="button"
                onClick={() => setSearchOnlyWiki(!searchOnlyWiki)}
                className={`absolute top-1/2 -translate-y-1/2 flex items-center gap-1 px-2 py-0.5 rounded-md border text-[9px] font-extrabold tracking-wide uppercase transition-all select-none z-20 ${query ? 'right-8' : 'right-2'
                  } ${searchOnlyWiki
                    ? 'bg-primeAccent/15 text-primeAccent border-primeAccent/30 shadow-sm'
                    : 'bg-sidebar/40 border-borderSubtle text-textTertiary hover:text-textPrimary hover:bg-bgHover'
                  }`}
              >
                <BookOpen size={10} />
                <span className="text-[12px] font-bold">Lab</span>
              </button>
            )}
            {query && (
              <X size={14} className="absolute right-3 top-1/2 -translate-y-1/2 text-textTertiary cursor-pointer hover:text-textPrimary z-20" onClick={() => { setQuery(''); handleSearch(''); }} />
            )}

            {showTagDrop && filteredTags.length > 0 && (
              <div className="absolute top-full left-0 right-0 mt-2 bg-header border border-borderSubtle rounded-xl shadow-2xl overflow-hidden z-50 max-h-56 overflow-y-auto custom-scrollbar">
                {filteredTags.map((t, idx) => (
                  <button key={t.tag} onClick={() => selectTag(t.tag)} className={`w-full text-left px-4 py-3 flex justify-between items-center transition-colors ${idx === activeIndex ? 'bg-primeAccent/10' : 'hover:bg-primeAccent/5'}`}>
                    <span className="text-[13px] text-textPrimary/80"><span className="text-primeAccent/60">#</span>{t.tag}</span>
                    <span className="text-[10px] text-textMuted font-mono">{t.count}</span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
      </div>

      <div className="relative flex flex-1 flex-col overflow-y-auto px-2 pb-2 pt-2 custom-scrollbar">
        {viewMode === 'notes' ? (
          <>
            {loading && displayedResults.length === 0 && (
              <div className="flex w-full animate-pulse flex-col divide-y divide-borderSubtle/60">
                {[1, 2, 3, 4].map((i) => (
                  <div key={i} className="flex flex-col gap-2 px-2 py-3">
                    <div className="flex justify-between items-center">
                      <div className="flex gap-1.5"><div className="w-10 h-4 bg-primeAccent/10 rounded"></div><div className="w-8 h-4 bg-bgHover rounded"></div></div>
                      <div className="w-12 h-3 bg-bgHover rounded"></div>
                    </div>
                    <div className="w-3/4 h-4 bg-bgHover rounded"></div>
                    <div className="w-full h-3 bg-bgHover/50 rounded mt-1"></div>
                    <div className="w-2/3 h-3 bg-bgHover/50 rounded"></div>
                  </div>
                ))}
              </div>
            )}
            {!loading && displayedResults.length === 0 && (
              <div className="flex w-full flex-col items-center px-4 py-16 text-center">
                <div className="w-12 h-12 rounded-2xl bg-primeAccent/5 flex items-center justify-center mb-4">
                  <Search size={20} className="text-primeAccent/40" />
                </div>
                <h3 className="text-[13px] font-bold mb-2 text-textSecondary">{searchOnlyWiki ? "未找到 Lab 档案" : "无相关记忆碎片"}</h3>
                <p className="text-[11px] text-textMuted leading-relaxed">
                  尝试更换关键词或标签，或者点击底部「新增文档」来记录新的内容。
                </p>
              </div>
            )}
            {displayedResults.length > 0 && (
              <div className="flex flex-col divide-y divide-borderSubtle/60">
                {displayedResults.map((item) => {
                  const isSelected = selectedItem?.id === item.id;
                  const cardTitle = item.ai_title || item.original_name || "未命名记录";
                  const watermark = getDateWatermark(item.created_at || item.CreatedAt);

                  return (
                    <SimpleListRow
                      key={item.id}
                      title={cardTitle}
                      watermark={watermark}
                      selected={isSelected}
                      onActivate={() => setSelectedItem(item)}
                      trailing={(
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            toggleLabItem(item.id);
                          }}
                          onKeyDown={(e) => e.stopPropagation()}
                          title={labBasket?.includes(item.id) ? "从实验室移除" : "加入实验室素材"}
                          aria-label={labBasket?.includes(item.id) ? `将 ${cardTitle} 从实验室素材中移除` : `将 ${cardTitle} 加入实验室素材`}
                          aria-pressed={labBasket?.includes(item.id)}
                          className={`shrink-0 rounded-md p-1.5 opacity-0 transition-all duration-200 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 active:scale-[0.98] [@media(hover:none)]:opacity-100 ${labBasket?.includes(item.id)
                            ? 'bg-primeAccent text-white-fixed'
                            : 'text-textTertiary hover:bg-primeAccent/10 hover:text-primeAccent'
                            }`}
                        >
                          <Beaker size={12} />
                        </button>
                      )}
                    />
                  );
                })}
              </div>
            )}
            {hasMore && (
              <div ref={loadMoreRef} className="flex shrink-0 items-center justify-center py-4">
                {loading ? (
                  <div className="flex items-center gap-2 text-[12px] text-textMuted">
                    <RefreshCcw size={12} className="animate-spin text-primeAccent" /> 加载中...
                  </div>
                ) : (
                  <button onClick={handleLoadMore} className="text-[12px] text-primeAccent hover:underline transition-all">
                    加载更多
                  </button>
                )}
              </div>
            )}
          </>
        ) : viewMode === 'chats' ? (
          <>
            {sessionLoading && chatSessions.length === 0 && (
              <div className="flex w-full animate-pulse flex-col divide-y divide-borderSubtle/60">
                {[1, 2, 3, 4].map((i) => (
                  <div key={i} className="flex flex-col gap-2 px-2 py-3">
                    <div className="flex gap-2 items-center"><div className="w-3 h-3 bg-bgHover rounded-full"></div><div className="w-16 h-3 bg-bgHover rounded"></div></div>
                    <div className="w-2/3 h-4 bg-bgHover rounded mt-1"></div>
                  </div>
                ))}
              </div>
            )}
            {!sessionLoading && chatSessions.length === 0 && (
              <div className="flex w-full flex-col items-center px-4 py-16 text-center">
                <div className="w-12 h-12 rounded-2xl bg-primeAccent/5 flex items-center justify-center mb-4">
                  <MessageSquare size={20} className="text-primeAccent/40" />
                </div>
                <h3 className="text-[13px] font-bold mb-2 text-textSecondary">暂无历史对话</h3>
                <p className="text-[11px] text-textMuted leading-relaxed">
                  你的新对话将会保存在这里。
                </p>
              </div>
            )}
            {chatSessions.length > 0 && (
              <div className="flex flex-col divide-y divide-borderSubtle/60">
                {chatSessions.map((session) => (
                  <SimpleListRow
                    key={session.id}
                    title={session.title || '无标题对话'}
                    meta={new Date(session.created_at).toLocaleDateString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })}
                    onActivate={() => loadChatSession(session.id)}
                    trailing={(
                      <button
                        type="button"
                        onClick={(e) => {
                          e.preventDefault();
                          e.stopPropagation();
                          handleDeleteSession(session.id);
                        }}
                        onKeyDown={(e) => e.stopPropagation()}
                        className={`flex shrink-0 items-center gap-1 rounded-md p-1.5 transition-all duration-200 active:scale-[0.98] ${confirmingId === session.id
                          ? 'bg-red-500 text-white shadow-lg shadow-red-500/20'
                          : 'text-textMuted hover:bg-red-400/10 hover:text-red-400'
                          }`}
                        title={confirmingId === session.id ? "再次点击确认删除" : "删除对话"}
                        aria-label={confirmingId === session.id ? "再次点击确认删除对话" : "删除对话"}
                      >
                        {confirmingId === session.id && <span className="animate-pulse px-1 text-xs font-bold uppercase">Sure?</span>}
                        <Trash2 size={14} />
                      </button>
                    )}
                  />
                ))}
              </div>
            )}
          </>
        ) : viewMode === 'graph' ? (
          <div className="flex w-full flex-col items-center px-4 py-16 text-center">
            <Network size={40} className="text-primeAccent mb-4 animate-pulse" />
            <h3 className="text-textPrimary font-medium mb-2">进入全景知识图谱</h3>
            <p className="text-textMuted text-xs">通过节点引力洞见记忆间的连结。</p>
          </div>
        ) : viewMode === 'lab' ? (
          <div className="w-full h-full flex flex-col relative overflow-hidden">
            <div className="mx-2 mb-2 flex shrink-0 items-center gap-2 border-b border-borderSubtle p-2 text-xs font-bold text-textTertiary">
              <Files size={14} /> 素材列表 ({labBasket.length})
            </div>

            {/* 上半部分素材列表，占满剩余高度，溢出滚动 */}
            <div className="flex min-h-0 flex-1 flex-col divide-y divide-borderSubtle/60 overflow-y-auto custom-scrollbar">
              {labBasket.length === 0 ? (
                <div className="flex flex-col items-center px-4 py-12 text-center">
                  <div className="w-12 h-12 rounded-2xl bg-primeAccent/5 flex items-center justify-center mb-4 border border-primeAccent/10">
                    <Beaker size={20} className="text-primeAccent/40" />
                  </div>
                  <h3 className="text-sm font-bold mb-2 text-textPrimary">实验室目前是空的</h3>
                  <p className="text-[11px] text-textMuted leading-relaxed">
                    请先在主列表中点击条目右侧的 <span className="text-primeAccent px-1.5 py-0.5 bg-primeAccent/10 rounded border border-primeAccent/20">烧杯图标</span> 挑选待处理的素材。
                  </p>
                  <button
                    onClick={() => setViewMode('notes')}
                    className="mt-4 text-[11px] font-bold uppercase tracking-widest text-primeAccent transition-all duration-200 hover:underline active:scale-[0.98]"
                  >
                    前往挑选素材 →
                  </button>
                </div>
              ) : (
                labBasket.map(id => {
                  const note = results.find(n => n.id === id);
                  if (!note) return null;
                  return (
                    <div
                      key={note.id}
                      className="group relative flex min-w-0 shrink-0 cursor-help items-center justify-between gap-2 px-2 py-2 transition-colors duration-200 hover:bg-bgHover"
                      onMouseEnter={(e) => {
                        setHoveredNote(note);
                        const cardRect = e.currentTarget.getBoundingClientRect();
                        const sidebarRect = sidebarRef.current?.getBoundingClientRect();
                        setHoveredPos({
                          top: cardRect.top,
                          sidebarRight: sidebarRect?.right ?? cardRect.right
                        });
                      }}
                    >
                      <h3 className="min-w-0 flex-1 truncate text-[13px] font-semibold leading-5 text-textSecondary transition-colors group-hover:text-textPrimary">
                        {note.original_name}
                      </h3>
                      <button
                        type="button"
                        onClick={() => toggleLabItem(note.id)}
                        className="shrink-0 rounded-md p-1.5 text-textTertiary transition-all duration-200 hover:bg-red-400/10 hover:text-red-400 active:scale-[0.98]"
                        title="移除"
                        aria-label={`移除 ${note.original_name}`}
                      >
                        <Trash2 size={12} />
                      </button>
                    </div>
                  );
                })
              )}
            </div>

            {/* 下半部分：固定在底部的 WIKI 关联配置面板 (归属切换固定在底部，已有 WIKI 下拉选择展现在上方) */}
            <div className="relative mx-2 mt-auto flex shrink-0 flex-col gap-3 border-t border-borderSubtle bg-modal pt-3">

              {/* 1. 追加至已有 WIKI 选择下拉面板 (在按钮上方展开) */}
              {labWikiMode === 'append' && (
                <div className="relative w-full" ref={wikiDropdownRef}>

                  {/* 触发器按钮：优雅展示当前选择的 WIKI 简述，带下拉指示器 */}
                  <button
                    type="button"
                    onClick={() => setShowWikiDropdown(!showWikiDropdown)}
                    className="w-full p-2 rounded-lg border border-borderSubtle bg-sidebar/20 hover:bg-card transition-all flex items-center justify-between text-left group min-h-[42px]"
                  >
                    {selectedWikiItem ? (
                      <div className="flex items-center gap-2 min-w-0 pr-2">
                        <div className="p-1 rounded bg-primeAccent/15 text-primeAccent shrink-0 flex items-center justify-center">
                          <BookOpen size={10} />
                        </div>
                        <div className="min-w-0">
                          <h4 className="text-[10px] font-extrabold truncate leading-tight group-hover:text-primeAccent transition-colors">
                            {selectedWikiItem.original_name || `WIKI #${selectedWikiItem.id}`}
                          </h4>
                          <p className="text-[8px] text-textMuted truncate mt-0.5">
                            {selectedWikiItem.ai_summary || '暂无摘要描述'}
                          </p>
                        </div>
                      </div>
                    ) : (
                      <span className="text-[9px] text-textMuted italic pl-1 flex items-center gap-1.5">
                        <BookOpen size={10} className="opacity-45" /> 点击选择目标 WIKI 档案...
                      </span>
                    )}
                    <ChevronDown size={11} className={`text-textMuted shrink-0 transition-transform duration-200 ${showWikiDropdown ? 'rotate-180 text-primeAccent' : ''}`} />
                  </button>

                  {/* 向上展开的浮动绝对定位搜索下拉列表 */}
                  {showWikiDropdown && (
                    <div className="absolute bottom-full left-0 right-0 mb-2 p-3 bg-card backdrop-blur-2xl border border-borderSubtle rounded-xl shadow-[0_-8px_30px_rgba(0,0,0,0.12)] z-50 flex flex-col gap-2 animate-in fade-in slide-in-from-bottom-2 duration-200">

                      {/* 下拉内部搜索框 */}
                      <div className="relative shrink-0">
                        <Search size={11} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-textMuted" />
                        <input
                          type="text"
                          placeholder="输入 WIKI 标题/摘要过滤..."
                          value={wikiSearchQuery}
                          onChange={(e) => setWikiSearchQuery(e.target.value)}
                          className="w-full bg-sidebar/50 border border-borderSubtle rounded-md pl-8 pr-7 py-1.5 text-[10px] focus:outline-none focus:border-primeAccent transition-colors text-textPrimary placeholder-textMuted"
                          onClick={(e) => e.stopPropagation()} // 防止点击输入框关闭下拉
                        />
                        {wikiSearchQuery && (
                          <X
                            size={11}
                            className="absolute right-2.5 top-1/2 -translate-y-1/2 text-textMuted hover:text-textPrimary cursor-pointer"
                            onClick={(e) => { e.stopPropagation(); setWikiSearchQuery(''); }}
                          />
                        )}
                      </div>

                      {/* 滚动 Wiki 列表 */}
                      <div className="max-h-[140px] overflow-y-auto space-y-1.5 custom-scrollbar pr-0.5 min-h-0">
                        {wikiLoading ? (
                          <div className="py-4 text-center text-[10px] text-primeAccent animate-pulse italic">
                            加载已有 WIKI...
                          </div>
                        ) : filteredWikis.length === 0 ? (
                          <div className="py-4 text-center text-[9px] text-textMuted">
                            无匹配的已有 WIKI
                          </div>
                        ) : (
                          filteredWikis.map((w) => {
                            const isSelected = labSelectedWikiId === w.id.toString();
                            return (
                              <div
                                key={w.id}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setLabSelectedWikiId(w.id.toString());
                                  setShowWikiDropdown(false); // 选择后自动关闭
                                }}
                                className={`p-2 rounded-md border transition-all cursor-pointer flex items-center justify-between gap-3 text-left ${isSelected
                                  ? 'bg-primeAccent/10 border-primeAccent text-textPrimary shadow-[0_2px_8px_rgba(255,215,0,0.06)]'
                                  : 'bg-accent-subtle/50 hover:bg-card border-borderSubtle text-textSecondary'
                                  }`}
                              >
                                <div className="flex items-center gap-2 min-w-0">
                                  <div
                                    className={`p-1 rounded shrink-0 flex items-center justify-center ${isSelected ? 'bg-primeAccent/25 text-primeAccent' : 'bg-bgHover text-textTertiary'
                                      }`}
                                  >
                                    <BookOpen size={10} />
                                  </div>
                                  <div className="min-w-0">
                                    <h4 className="text-[10px] font-bold truncate leading-tight">
                                      {w.original_name || `WIKI #${w.id}`}
                                    </h4>
                                    <p className="text-[8px] text-textMuted truncate mt-0.5">
                                      {w.ai_summary || '暂无摘要描述'}
                                    </p>
                                  </div>
                                </div>
                                {isSelected && (
                                  <div className="w-3.5 h-3.5 rounded-full bg-primeAccent flex items-center justify-center text-white-fixed shrink-0">
                                    <Check size={8} strokeWidth={3} />
                                  </div>
                                )}
                              </div>
                            );
                          })
                        )}
                      </div>

                    </div>
                  )}

                </div>
              )}

              {/* 2. 标题和 WIKI 模式切换 (永久居最底部不动) */}
              <div className="flex items-center justify-between pb-1 shrink-0">
                <span className="text-[10px] font-extrabold text-textSecondary uppercase tracking-widest flex items-center gap-1.5 select-none">
                  <Zap size={11} className="text-primeAccent animate-pulse" /> 归属 Wiki 档案
                </span>

                <div className="flex items-center gap-0.5 bg-bgHover p-0.5 rounded-lg border border-borderSubtle">
                  <button
                    type="button"
                    onClick={() => setLabWikiMode('new')}
                    className={`px-3 py-1 text-[9px] rounded-md transition-all font-extrabold ${labWikiMode === 'new'
                      ? 'bg-primeAccent text-white shadow-sm'
                      : 'text-textTertiary hover:text-textPrimary bg-transparent'
                      }`}
                  >
                    创建新 WIKI
                  </button>
                  <button
                    type="button"
                    onClick={() => setLabWikiMode('append')}
                    className={`px-3 py-1 text-[9px] rounded-md transition-all font-extrabold ${labWikiMode === 'append'
                      ? 'bg-primeAccent text-white shadow-sm'
                      : 'text-textTertiary hover:text-textPrimary bg-transparent'
                      }`}
                  >
                    追加至 WIKI
                  </button>
                </div>
              </div>

            </div>
          </div>
        ) : viewMode === 'image_gen' ? (
          <ImageGenSidebarItem />
        ) : viewMode === 'wiki' ? (
          <>
            {wikiEntitiesLoading ? (
              <div className="py-10 flex justify-center items-center text-primeAccent/50">
                  <RefreshCcw size={16} className="animate-spin" />
              </div>
            ) : filteredWikiEntities.length === 0 ? (
              <div className="flex flex-col items-center py-10 text-center text-xs text-textMuted">
                  <BookOpen size={24} className="mb-2 opacity-20" />
                  暂无百科词条
              </div>
            ) : (
              <div className="flex flex-col divide-y divide-borderSubtle/60">
                {filteredWikiEntities.map((wiki) => {
                  const isSelected = selectedItem?.type === 'wiki' && selectedItem.id === wiki.id;
                  return (
                      <SimpleListRow
                          key={wiki.id}
                          title={wiki.name}
                          selected={isSelected}
                          onActivate={() => setSelectedItem({ type: 'wiki', id: wiki.id, name: wiki.name, summary: wiki.summary })}
                      />
                  );
                })}
              </div>
            )}
          </>
        ) : null}
      </div>

      {/* Floating Portal-like Bubble for Lab Mode - rendered via Portal to escape overflow-hidden */}
      {viewMode === 'lab' && hoveredNote && createPortal(
        <div
          className="fixed z-[100] transition-all duration-200"
          style={{
            left: `${hoveredPos.sidebarRight + 16}px`,
            top: `${Math.max(16, hoveredPos.top)}px`,
            width: '420px'
          }}
        >
          <div className="bg-card backdrop-blur-xl p-5 rounded-2xl border shadow-[0_20px_50px_rgba(0,0,0,0.8)] flex flex-col max-h-[500px] relative animate-in fade-in zoom-in duration-200 border-borderSubtle">
            {/* Triangle Pointer */}
            <div className="absolute top-6 -left-1.5 w-3 h-3 bg-card border-l border-t rotate-[-45deg] border-borderSubtle"></div>

            <div className="text-[10px] text-primeAccent font-bold mb-3 uppercase tracking-widest flex justify-between border-b pb-2 shrink-0 border-borderSubtle">
              <span>SOURCE PREVIEW</span>
              <span className="font-mono pl-2 truncate text-textMuted">ID: {hoveredNote.id}</span>
            </div>

            <pre className="flex-1 overflow-y-auto text-[11px] text-textSecondary leading-relaxed font-mono whitespace-pre-wrap break-words select-text scrollbar-hide">
              {hoveredNote.ocr_text || "NO CONTENT AVAILABLE"}
            </pre>
          </div>
        </div>,
        document.body
      )}

      {!showTrash && viewMode === 'notes' && (
        <div className="shrink-0 border-t border-borderSubtle bg-modal px-4 pb-4 pt-3">
          <input type="file" accept="image/*,.pdf,.docx,.txt,.ini,.yml,.yaml,.md,.json,.xml,.csv" ref={fileInputRef} onChange={handleUpload} className="hidden" />



          <div className="flex gap-2">
            <button onClick={() => fileInputRef.current?.click()} disabled={uploading} className="flex flex-1 items-center justify-center gap-2 rounded-lg border border-borderSubtle py-2 text-xs text-textSecondary transition-all duration-200 hover:bg-bgHover hover:text-textPrimary active:scale-[0.98]">
              {uploading ? "吸入中..." : <><UploadCloud size={14} /> 上传文件</>}
            </button>
            <button
              onClick={async () => {
                setTextSubmitting(true);
                await handleTextSubmit();
                setTextSubmitting(false);
              }}
              disabled={textSubmitting}
              className={`flex flex-1 items-center justify-center gap-2 rounded-lg border py-2 text-xs text-textSecondary transition-all duration-200 hover:text-textPrimary active:scale-[0.98] ${textSubmitting ? 'border-primeAccent/50 bg-primeAccent/10 text-primeAccent' : 'border-borderSubtle bg-sidebar hover:bg-bgHover'}`}
            >
              <Plus size={14} /> 新增文档
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

function getDateWatermark(value) {
  if (!value) return null;
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return null;
  return {
    label: `${String(date.getMonth() + 1).padStart(2, '0')}.${String(date.getDate()).padStart(2, '0')}`,
    dateTime: date.toISOString(),
    title: date.toLocaleString('zh-CN', { hour12: false }),
  };
}

// 左侧列表统一为单行目录条目，仅保留标题、必要元信息与操作。
function SimpleListRow({ title, meta, watermark, selected = false, onActivate, trailing }) {
  return (
    <div
      className={`group relative flex min-w-0 shrink-0 items-center overflow-hidden transition-colors duration-200 ${
        selected ? 'bg-primeAccent/10' : 'bg-transparent hover:bg-bgHover'
      }`}
    >
      {selected && (
        <span aria-hidden="true" className="absolute inset-y-1 left-0 w-0.5 rounded-r bg-primeAccent" />
      )}
      {watermark && (
        <time
          dateTime={watermark.dateTime}
          title={watermark.title}
          className="pointer-events-none absolute right-9 top-1/2 z-0 -translate-y-1/2 select-none whitespace-nowrap font-mono text-2xl font-black italic leading-none tracking-tighter text-primeAccent/15 opacity-0 transition-opacity duration-200 group-hover:opacity-100 group-focus-within:opacity-100 [@media(hover:none)]:opacity-100"
        >
          {watermark.label}
        </time>
      )}
      <button
        type="button"
        aria-current={selected ? 'true' : undefined}
        onClick={onActivate}
        className="relative z-10 flex min-w-0 flex-1 items-center gap-2 px-2 py-2 text-left outline-none transition-all duration-200 active:scale-[0.98] focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primeAccent/60"
      >
        <span className={`min-w-0 flex-1 truncate text-[13px] font-semibold leading-5 transition-colors ${
          selected ? 'text-primeAccent' : 'text-textPrimary group-hover:text-primeAccent/80'
        }`}>
          {title}
        </span>
        {meta && <span className="shrink-0 text-[11px] text-textMuted">{meta}</span>}
      </button>
      {trailing && (
        <div className="relative z-10 flex shrink-0 items-center pr-2">{trailing}</div>
      )}
    </div>
  );
}

function ImageGenSidebarItem() {
  const { mode } = useTheme();
  const isLight = mode === 'light';

  const [prompt, setPrompt] = useState('');
  const [model, setModel] = useState('gpt-image-2');
  const [quantity, setQuantity] = useState(1);
  const [ratio, setRatio] = useState('auto');
  const [resolution, setResolution] = useState('2k');
  const [generating, setGenerating] = useState(false);

  useEffect(() => {
    if (resolution === '4k') {
      const valid4kRatios = ['16:9', '9:16', '2:1', '1:2', '21:9', '9:21'];
      if (!valid4kRatios.includes(ratio)) {
        setRatio('16:9');
      }
    }
  }, [resolution, ratio]);

  const handleGenerate = async () => {
    if (!prompt.trim() || generating) return;
    setGenerating(true);
    window.dispatchEvent(new Event('IMAGE_GEN_START'));
    try {
      await generateImage(prompt.trim(), model, quantity, ratio, resolution);
      setPrompt('');
      window.dispatchEvent(new Event('IMAGE_GEN_REFRESH'));
    } catch (e) {
      alert("生图失败: " + e.message);
      window.dispatchEvent(new Event('IMAGE_GEN_END'));
    }
    setGenerating(false);
  };

  return (
    <div className="flex h-full w-full animate-in flex-col gap-4 px-2 pb-4 slide-in-from-left-4 duration-500 fade-in">
      <div className="flex flex-col gap-2">
        <label className="text-[10px] uppercase tracking-wider font-bold text-textTertiary">引擎 MODEL</label>
        <select
          value={model}
          onChange={e => setModel(e.target.value)}
          className="w-full rounded-lg border border-borderSubtle bg-sidebar p-2 text-xs outline-none transition-all duration-200 appearance-none focus:border-primeAccent/50"
        >
          <option value="gpt-image-2">GPT Image 2</option>
          <option value="flux">Flux AI</option>
          <option value="dall-e-3">DALL-E 3</option>
        </select>
      </div>

      <div className="grid grid-cols-3 gap-2">
        <div className="flex flex-col gap-1.5 flex-1">
          <label className="text-[10px] uppercase tracking-wider font-bold text-textTertiary">数量</label>
          <select value={quantity} onChange={e => setQuantity(Number(e.target.value))} className="p-2 text-xs rounded-lg border outline-none bg-sidebar border-borderSubtle">
            <option value={1}>1 张</option>
            <option value={2}>2 张</option>
            <option value={3}>3 张</option>
            <option value={4}>4 张</option>
          </select>
        </div>
        <div className="flex flex-col gap-1.5 flex-1">
          <label className="text-[10px] uppercase tracking-wider font-bold text-textTertiary">档位</label>
          <select value={resolution} onChange={e => setResolution(e.target.value)} className="p-2 text-xs rounded-lg border outline-none bg-sidebar border-borderSubtle">
            <option value="1k">1K 标准</option>
            <option value="2k">2K 推荐</option>
            <option value="4k">4K 极致</option>
          </select>
        </div>
        <div className="flex flex-col gap-1.5 flex-1">
          <label className="text-[10px] uppercase tracking-wider font-bold text-textTertiary">比例</label>
          <select value={ratio} onChange={e => setRatio(e.target.value)} className="p-2 text-xs rounded-lg border outline-none bg-sidebar border-borderSubtle">
            {resolution !== '4k' && <option value="auto">Auto</option>}
            {resolution !== '4k' && <option value="1:1">1:1</option>}
            {resolution !== '4k' && <option value="3:2">3:2</option>}
            {resolution !== '4k' && <option value="4:3">4:3</option>}
            <option value="16:9">16:9</option>
            <option value="9:16">9:16</option>
            <option value="2:1">2:1</option>
            <option value="1:2">1:2</option>
            <option value="21:9">21:9</option>
            <option value="9:21">9:21</option>
          </select>
        </div>
      </div>

      <div className="flex flex-col gap-2 flex-1 relative">
        <label className="text-[10px] uppercase tracking-wider font-bold text-textTertiary">描述 PROMPT</label>
        <div className="flex-1 relative rounded-xl border transition-all flex flex-col min-h-[300px] max-h-[600px] bg-sidebar border-borderSubtle focus-within:border-primeAccent/50 focus-within:bg-modal">
          <textarea
            value={prompt}
            onChange={e => setPrompt(e.target.value)}
            placeholder="你想生成的画面..."
            rows={6}
            className="w-full flex-1 resize-none bg-transparent p-3 text-[13px] leading-relaxed outline-none custom-scrollbar"
          />
          <div className="p-3 border-t flex justify-between items-center shrink-0 border-borderSubtle">
            <span className="text-[10px] text-textMuted uppercase font-mono tracking-widest pl-1">Image<br />Gen</span>
            <button
              onClick={handleGenerate}
              disabled={generating || !prompt.trim()}
              className={`px-4 py-1.5 rounded-lg flex items-center gap-2 text-xs font-bold transition-all ${generating || !prompt.trim() ? 'opacity-50 cursor-not-allowed bg-black/10 text-textTertiary border border-borderSubtle' : 'bg-primeAccent text-black hover:bg-yellow-400 hover:shadow-[0_0_15px_rgba(255,215,0,0.4)]'}`}
            >
              {generating ? <RefreshCcw size={14} className="animate-spin" /> : <Zap size={14} />}
              {generating ? '渲染中...' : '生成'}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
