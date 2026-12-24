import React, { useState, useEffect, useLayoutEffect, useRef } from 'react';
import 'katex/dist/katex.min.css';
import './index.css';
import { BookOpen } from 'lucide-react';
import { getTrash, searchNotes, deleteNote, restoreNote, uploadNote, createTextNote, updateNoteText, updateNoteStatus, askAIStream, getChatMessages, batchArchiveNotes, getNote, synthesizeNotes, saveSynthesizedNote, appendSynthesizedNotes, saveAppendedNote } from './api/noteApi';
import { promptPresets } from './constants/promptPresets';
import { useSSE } from './hooks/useSSE';
import { useHistoryRouter } from './hooks/useHistoryRouter';
import { useTheme } from './context/ThemeContext';
import { ToastProvider, useToast } from './context/ToastContext';
import { getSSEEventConfig, DEFAULT_TOAST_CONFIG } from './constants/sseEvents';
import Sidebar from './components/Sidebar';
import Detail from './components/Detail';
import EmptyState from './components/EmptyState';
import Lightbox from './components/Lightbox';
import MarkdownRenderer from './components/MarkdownRenderer';
import SettingsModal from './components/SettingsModal';
import GraphView from './components/GraphView';
import LabView from './components/LabView';
import WikiView from './components/WikiView';
import NavRail from './components/NavRail';
import LoginOverlay from './components/LoginOverlay';
import PublicSharePage from './components/PublicSharePage';
import ImageGenView from './components/ImageGenView';
import ToastContainer from './components/ToastContainer';
import SaveConfirmModal from './components/SaveConfirmModal';
import MentionInput from './components/MentionInput';
import { checkAuth } from './api/authApi';
import LinkPreviewPortal from './components/LinkPreviewPortal';
import useLinkPreview from './hooks/useLinkPreview';
import WikiPrompt from './components/WikiPrompt';

// 智能引证极精致折叠渲染组件
const CitationsSection = ({ references, onSelectRef }) => {
  const [isOpen, setIsOpen] = useState(false);

  return (
    <div className="mt-2.5 pt-2 border-t border-borderSubtle/60">
      {/* 紧凑精致的可点击折叠头部 */}
      <button
        onClick={() => setIsOpen(!isOpen)}
        className="w-full flex items-center justify-between py-0.5 text-textSecondary hover:text-primeAccent transition-colors group cursor-pointer border-none bg-transparent outline-none focus:outline-none"
      >
        <div className="flex items-center gap-1.5 text-[11px] font-semibold tracking-wide">
          <div className={`w-1.5 h-1.5 rounded-full bg-primeAccent ${isOpen ? 'animate-pulse' : 'opacity-60'}`}></div>
          <span className="font-sans">智能引证 ({references.length})</span>
        </div>
        <div className="flex items-center gap-1 text-[10px] font-mono opacity-80 uppercase tracking-widest shrink-0 text-textTertiary group-hover:text-primeAccent">
          <span>{isOpen ? '收起' : '展开'}</span>
          <svg
            className={`w-3.5 h-3.5 transform transition-transform duration-200 ${isOpen ? 'rotate-180' : ''}`}
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2.5"
            strokeLinecap="round"
            strokeLinejoin="round"
          >
            <polyline points="6 9 12 15 18 9" />
          </svg>
        </div>
      </button>

      {/* 展开内容 */}
      {isOpen && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 mt-2 select-none">
          {references.map(ref => (
            <div
              key={ref.id}
              onClick={() => onSelectRef(ref)}
              className="flex items-start gap-2.5 p-2 rounded-xl border transition-all cursor-pointer bg-card/20 backdrop-blur-sm border-borderSubtle/50 hover:bg-bgHover hover:border-primeAccent/25 hover:shadow-md group relative overflow-hidden text-[11px] min-w-0"
            >
              {/* 背景装饰微弱高光 */}
              <div className="absolute -right-2 -top-2 w-8 h-8 bg-primeAccent/3 rounded-full blur-lg group-hover:bg-primeAccent/6 transition-colors"></div>
              
              {/* 图标列 - 缩紧为 28px 精致尺寸 */}
              <div className="w-7 h-7 rounded-lg bg-bgSubtle flex items-center justify-center text-textTertiary shrink-0 border border-borderSubtle/50 group-hover:text-primeAccent group-hover:border-primeAccent/10 transition-colors mt-0.5">
                {ref.file_type?.includes('image') ? (
                  <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/></svg>
                ) : ref.file_type?.includes('pdf') ? (
                  <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5L14.5 2z"/><polyline points="14 2 14 8 20 8"/></svg>
                ) : (
                  <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5L14.5 2z"/><polyline points="14 2 14 8 20 8"/><line x1="16" x2="8" y1="13" y2="13"/><line x1="16" x2="8" y1="17" y2="17"/><line x1="10" x2="8" y1="9" y2="9"/></svg>
                )}
              </div>

              {/* 文本列：多行垂直对齐 */}
              <div className="min-w-0 flex-1 flex flex-col justify-center min-h-[28px]">
                <div className="flex items-center justify-between gap-1.5 mb-0.5">
                  <span className="font-semibold text-textPrimary truncate group-hover:text-primeAccent transition-colors text-[11px] leading-tight">
                    {ref.ai_title || ref.original_name}
                  </span>
                  {ref.score && (
                    <span className="text-[9px] font-mono text-primeAccent/50 shrink-0 select-none">
                      {Math.round(ref.score * 100)}%
                    </span>
                  )}
                </div>
                {/* AI 提炼摘要 */}
                <div className="text-[10px] text-textTertiary line-clamp-1 group-hover:text-textSecondary transition-colors leading-relaxed">
                  {ref.ai_summary || '点击查看文档详情...'}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};

// 内层组件，在 ToastProvider 内部使用 useToast
function AppContent() {
  const [query, setQuery] = useState('');
  const [searchOnlyWiki, setSearchOnlyWiki] = useState(false);
  const [results, setResults] = useState([]);
  const [page, setPage] = useState(1);
  const [hasMore, setHasMore] = useState(false);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [selectedItem, setSelectedItem] = useState(null);
  const [showTrash, setShowTrash] = useState(false);
  const [previewImage, setPreviewImage] = useState(null);
  const [showSettings, setShowSettings] = useState(false);
  const [settingsTab, setSettingsTab] = useState(null);
  const [isLoggedIn, setIsLoggedIn] = useState(false);
  const [isAuthChecking, setIsAuthChecking] = useState(true);
  const { mode } = useTheme();
  const { showToast } = useToast();
  const isLight = mode === 'light';
  
  // Persist graph data to avoid re-fetching
  const [cachedGraphData, setCachedGraphData] = useState(null);

  // 灵感碰撞缓存状态
  const [serendipityData, setSerendipityData] = useState(null);

  const [chatHistory, setChatHistory] = useState([]); // [{role: 'user', content: ''}, {role: 'assistant', content: ''}]
  const [currentSessionId, setCurrentSessionId] = useState(0);
  const [askLoading, setAskLoading] = useState(false);
  const [viewMode, setViewMode] = useState('notes'); // App level viewMode to show Graph full screen
  const [labBasket, setLabBasket] = useState([]); // 暂存待聚合的碎片 IDs
  const [labPrompt, setLabPrompt] = useState(promptPresets[0].prompt);
  const [labGenerating, setLabGenerating] = useState(false);
  const [labResult, setLabResult] = useState(null);
  const [labError, setLabError] = useState(null);
  const [labWikiMode, setLabWikiMode] = useState('new');
  const [labSelectedWikiId, setLabSelectedWikiId] = useState('');
  const [labArchiveChecked, setLabArchiveChecked] = useState(true);

  const handleLabSynthesize = async () => {
    if (labBasket.length === 0) return;
    setLabGenerating(true);
    setLabError(null);
    try {
      let data;
      if (labWikiMode === 'append' && labSelectedWikiId) {
        data = await appendSynthesizedNotes(labSelectedWikiId, labBasket, labPrompt);
      } else {
        data = await synthesizeNotes(labBasket, labPrompt);
      }
      setLabResult({
        title: data.title,
        content: data.content
      });
    } catch (e) {
      setLabError(e.message);
    } finally {
      setLabGenerating(false);
    }
  };

  const handleLabSave = async () => {
    if (!labResult) return;
    setLabGenerating(true);
    setLabError(null);
    try {
      if (labWikiMode === 'append' && labSelectedWikiId) {
        await saveAppendedNote(labSelectedWikiId, labBasket, labResult.content);
      } else {
        await saveSynthesizedNote(labBasket, labResult.title, labResult.content);
      }
      if (labArchiveChecked && labBasket.length > 0) {
        try {
          await batchArchiveNotes(labBasket, true);
        } catch (e) {
          console.error(e);
        }
      }
      setLabBasket([]);
      setLabResult(null);
      setViewMode('notes');
      executeSearch(query);
    } catch (e) {
      setLabError(e.message);
    } finally {
      setLabGenerating(false);
    }
  };
  const chatScrollRef = useRef(null);
  const chatScrollPositionsRef = useRef(new Map());
  const shouldStickToBottomRef = useRef(true);
  const prevChatViewModeRef = useRef(viewMode);
  const currentSessionIdRef = useRef(currentSessionId);
  currentSessionIdRef.current = currentSessionId;
  const detailSaveRef = useRef(null);
  const [hasUnsavedDetail, setHasUnsavedDetail] = useState(false);
  const [pendingSelectItem, setPendingSelectItem] = useState(null);
  const [showSaveConfirm, setShowSaveConfirm] = useState(false);
  const [isConfirmSaving, setIsConfirmSaving] = useState(false);
  const [pendingRouteUrl, setPendingRouteUrl] = useState(null);
  const [followUpInput, setFollowUpInput] = useState('');

  const {
    visible: previewVisible,
    loading: previewLoading,
    data: previewData,
    coords: previewCoords,
    onCardMouseEnter,
    onCardMouseLeave
  } = useLinkPreview();

  const isRoutingRef = useRef(false);
  const searchTimeoutRef = useRef(null);

  const { parseUrlToState, syncStateToUrl } = useHistoryRouter({
    hasUnsavedDetail,
    onRouteMatch: async ({ viewMode: routeViewMode, showTrash: routeShowTrash, selectedId, currentSessionId: routeSessionId }) => {
      isRoutingRef.current = true;
      setViewMode(routeViewMode);
      setShowTrash(routeShowTrash);

      try {
        if (routeViewMode === 'notes') {
          if (selectedId) {
            const noteData = await getNote(selectedId);
            setSelectedItem(noteData);
          } else {
            setSelectedItem(null);
          }
        } else if (routeViewMode === 'chats') {
          setSelectedItem(null);
          const targetSessionId = routeSessionId ? parseInt(routeSessionId, 10) : 0;
          if (targetSessionId && targetSessionId === currentSessionId && chatHistory.length > 0) {
            // 从笔记详情/浏览器返回同一会话：保留已加载消息与滚动位置，避免重新拉取后跳到底部
          } else if (targetSessionId) {
            shouldStickToBottomRef.current = true;
            chatScrollPositionsRef.current.delete(targetSessionId);
            setLoading(true);
            const messages = await getChatMessages(targetSessionId);
            setChatHistory(messages.map(m => ({ role: m.role, content: m.content, references: m.references })));
            setCurrentSessionId(targetSessionId);
            setLoading(false);
          } else {
            chatScrollPositionsRef.current.delete(0);
            setChatHistory([]);
            setCurrentSessionId(0);
          }
        } else if (routeViewMode === 'wiki') {
          if (selectedId) {
            setSelectedItem({ type: 'wiki', id: parseInt(selectedId, 10) });
          } else {
            setSelectedItem(null);
          }
        } else {
          setSelectedItem(null);
        }
      } catch (e) {
        console.error(e);
        setSelectedItem(null);
        setLoading(false);
      } finally {
        setTimeout(() => {
          isRoutingRef.current = false;
        }, 50);
      }
    },
    onUnsavedIntercept: (targetUrl) => {
      setPendingRouteUrl(targetUrl);
      setShowSaveConfirm(true);
    }
  });

  const isChatNearBottom = (el) => el.scrollHeight - el.scrollTop - el.clientHeight <= 80;

  const handleChatScroll = () => {
    const el = chatScrollRef.current;
    if (!el) return;
    chatScrollPositionsRef.current.set(currentSessionIdRef.current, el.scrollTop);
    shouldStickToBottomRef.current = isChatNearBottom(el);
  };

  useLayoutEffect(() => {
    const el = chatScrollRef.current;
    const wasInChat = prevChatViewModeRef.current === 'chats';
    prevChatViewModeRef.current = viewMode;
    if (!el || viewMode !== 'chats') return;

    if (!wasInChat) {
      const savedTop = chatScrollPositionsRef.current.get(currentSessionId);
      if (savedTop != null) {
        el.scrollTop = savedTop;
        shouldStickToBottomRef.current = isChatNearBottom(el);
        return;
      }
      shouldStickToBottomRef.current = true;
    }

    if (shouldStickToBottomRef.current) {
      el.scrollTop = el.scrollHeight;
    }
  }, [chatHistory, askLoading, viewMode, selectedItem, currentSessionId]);

  // Auth check on mount
  useEffect(() => {
    const initAuth = async () => {
      const ok = await checkAuth();
      setIsLoggedIn(ok);
      setIsAuthChecking(false);
    };
    initAuth();
  }, []);

  // SSE 实时推送：根据事件类型执行相应动作并显示 toast
  useSSE({
    url: '/api/stream',
    enabled: isLoggedIn && !showTrash && !window.location.pathname.startsWith('/s/'),
    onMessage: (data) => {
      console.log("[SSE] Message received:", data);

      if (data === 'wiki_sniffed') {
        return; // 嗅探事件由 WikiPrompt 专用组件负责响应
      }

      if (data === 'wiki_compiled') {
        window.dispatchEvent(new Event('WIKI_LIST_REFRESH'));
        return; // Wiki 编译/融合完成，静默刷新 Wiki 列表
      }

      const eventConfig = getSSEEventConfig(data);

      if (eventConfig) {
        // 已定义的事件：执行动作 + 显示 toast
        if (eventConfig.action === 'refresh_list') {
          executeSearch(query);
          window.dispatchEvent(new Event('WIKI_LIST_REFRESH'));
        } else if (eventConfig.action === 'image_gen_refresh') {
          window.dispatchEvent(new Event('IMAGE_GEN_REFRESH'));
        } else if (
          eventConfig.action === 'review_ready' ||
          eventConfig.action === 'review_empty' ||
          eventConfig.action === 'review_failed'
        ) {
          // 无论成功、无碎片还是失败，都通知回顾页结束加载状态
          window.dispatchEvent(new CustomEvent('REVIEW_FINISHED', {
            detail: { status: eventConfig.action },
          }));
        } else if (eventConfig.action === 'weixin_msg') {
          window.dispatchEvent(new Event('WEIXIN_MSG'));
        } else if (eventConfig.action === 'weixin_status') {
          window.dispatchEvent(new Event('WEIXIN_STATUS'));
        }
        showToast(eventConfig.message, {
          duration: eventConfig.duration,
          type: eventConfig.type,
        });
      } else {
        // 未定义的普通消息：显示消息内容
        showToast(data, DEFAULT_TOAST_CONFIG);
      }
    },
  });

  // 1. 当首次登录成功时，由 URL 解析初始状态
  useEffect(() => {
    if (!isLoggedIn) return;
    parseUrlToState();
  }, [isLoggedIn, parseUrlToState]);

  // 同步状态到 URL
  useEffect(() => {
    if (isLoggedIn && !isRoutingRef.current) {
      syncStateToUrl(viewMode, showTrash, selectedItem, currentSessionId);
    }
  }, [viewMode, showTrash, selectedItem, currentSessionId, isLoggedIn, syncStateToUrl]);

  // 2. 当首次登录或显式切换回收站/搜索指令变化时，负责加载对应数据
  useEffect(() => {
    if (!isLoggedIn) return;

    if (searchTimeoutRef.current) {
      clearTimeout(searchTimeoutRef.current);
    }
    
    // 只有在非路由初始化的情况下，切换数据源才立即清空详情
    if (!isRoutingRef.current) {
      setSelectedItem(null);
    }

    searchTimeoutRef.current = setTimeout(() => {
      if (showTrash) {
        loadTrashData();
      } else {
        executeSearch(query, searchOnlyWiki, 1);
      }
    }, 500);

    return () => {
      if (searchTimeoutRef.current) {
        clearTimeout(searchTimeoutRef.current);
      }
    };
  }, [isLoggedIn, showTrash, query, searchOnlyWiki]);

  // 全局键盘事件监听
  useEffect(() => {
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') {
        if (previewImage) {
          setPreviewImage(null);
        } else if (selectedItem) {
          guardedSetSelectedItem(null);
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [previewImage, selectedItem, hasUnsavedDetail]);

  // 监听打开提及笔记事件
  useEffect(() => {
    const handleOpenNote = async (e) => {
      const { id } = e.detail;
      try {
        const noteData = await getNote(id);
        if (noteData) {
          if (viewMode === 'chats' && chatHistory.length > 0) {
            // 在对话中点击预览/引证：用上层详情覆盖层打开笔记，保持对话视图与滚动位置
            if (hasUnsavedDetail && selectedItem) {
              setPendingSelectItem(noteData);
              setShowSaveConfirm(true);
            } else {
              setSelectedItem(noteData);
            }
          } else {
            guardedSetSelectedItem(noteData);
          }
        }
      } catch (err) {
        console.error("Failed to open note from mention click:", err);
      }
    };
    window.addEventListener('open-note', handleOpenNote);
    return () => window.removeEventListener('open-note', handleOpenNote);
  }, [viewMode, chatHistory.length, hasUnsavedDetail, selectedItem]);

  // 拦截切换：有未保存修改时弹窗确认
  const guardedSetSelectedItem = (nextItem) => {
    if (hasUnsavedDetail && selectedItem) {
      setPendingSelectItem(nextItem);
      setShowSaveConfirm(true);
      return;
    }
    setSelectedItem(nextItem);
    if (nextItem) {
      if (nextItem.type === 'wiki') {
        setViewMode('wiki');
      } else {
        setViewMode('notes');
      }
    }
  };

  const loadTrashData = async () => {
    setLoading(true);
    try {
      const data = await getTrash();
      setResults(data);
    } catch (e) {
      console.error(e);
    }
    setLoading(false);
  };

  const executeSearch = async (q, onlyWiki = searchOnlyWiki, newPage = 1) => {
    if (searchTimeoutRef.current) {
      clearTimeout(searchTimeoutRef.current);
    }
    if (showTrash) return;
    if (newPage === 1) {
      setLoading(true);
    }
    try {
      const data = await searchNotes(q, onlyWiki, newPage);
      if (newPage === 1) {
        setResults(data.data);
      } else {
        setResults(prev => {
          // 避免重复，基于 ID 过滤
          const existingIds = new Set(prev.map(item => item.id));
          const newItems = data.data.filter(item => !existingIds.has(item.id));
          return [...prev, ...newItems];
        });
      }
      setPage(newPage);
      setHasMore(data.hasMore);
      setTotal(data.total);
    } catch (e) {
      console.error(e);
    }
    setLoading(false);
  };

  const handleLoadMore = () => {
    if (!loading && hasMore) {
      executeSearch(query, searchOnlyWiki, page + 1);
    }
  };


  const executeAskAI = async (q) => {
    if (!q.trim()) return;
    setSelectedItem(null);

    let activeSessionId = currentSessionId;
    let activeHistory = chatHistory;

    // 如果当前不在 chats 视图下（如在首页或其它模块），说明是从首页输入框直接直接发起的提问，
    // 强制不继承任何未关闭的残留 session_id，彻底重置为空历史与 0 标识以强行新增会话！
    if (viewMode !== 'chats') {
      activeSessionId = 0;
      activeHistory = [];
      setCurrentSessionId(0);
      setChatHistory([]);
    }

    setViewMode('chats');

    // 构建新的历史记录
    const newUserMsg = { role: 'user', content: q };
    const updatedHistory = [...activeHistory, newUserMsg];
    shouldStickToBottomRef.current = true;
    chatScrollPositionsRef.current.delete(activeSessionId);
    setChatHistory(updatedHistory);
    setAskLoading(true);

    // 网络到达的 token 往往成簇突发；这里用独立节奏器按字符匀速揭示。
    // 缓冲越厚揭示越快，既避免整段突然跳出，也不会明显落后于模型输出。
    const STREAM_TICK_MS = 45;
    let receivedText = '';
    let targetChars = [];
    let revealedCount = 0;
    let revealTimer = null;
    let finalPayload = null;
    let finalized = false;
    let hadDelta = false;
    let resolveReveal;
    const revealFinished = new Promise(resolve => { resolveReveal = resolve; });

    const stopRevealTimer = () => {
      if (revealTimer) {
        clearInterval(revealTimer);
        revealTimer = null;
      }
    };

    const appendVisibleText = (chunk) => {
      if (!chunk) return;
      setChatHistory(prev => {
        const next = [...prev];
        const last = next[next.length - 1];
        if (last?.role === 'assistant' && last.streaming) {
          next[next.length - 1] = { ...last, content: last.content + chunk };
        } else {
          next.push({ role: 'assistant', content: chunk, references: [], streaming: true });
        }
        return next;
      });
    };

    const finalizeStream = () => {
      if (finalized) return;
      finalized = true;
      stopRevealTimer();
      const payload = finalPayload;
      setChatHistory(prev => {
        const next = [...prev];
        const last = next[next.length - 1];
        const finalMessage = {
          role: 'assistant',
          content: payload.answer,
          references: payload.references || [],
        };
        if (last?.role === 'assistant' && last.streaming) {
          next[next.length - 1] = finalMessage;
        } else {
          next.push(finalMessage);
        }
        return next;
      });
      setCurrentSessionId(payload.session_id);
      setAskLoading(false);
      resolveReveal?.();
    };

    const tickReveal = () => {
      if (finalized) return;
      const total = targetChars.length;
      const backlog = total - revealedCount;
      if (backlog <= 0) {
        if (finalPayload) finalizeStream();
        return;
      }
      // 流式阶段保持平稳；收到 done 后温和加速，把剩余尾文顺滑送完。
      const baseSpeed = finalPayload ? 130 : 82;
      const speed = Math.min(
        finalPayload ? 320 : 240,
        Math.max(baseSpeed, baseSpeed + backlog * (finalPayload ? 2.4 : 1.9)),
      );
      const step = Math.min(backlog, Math.max(1, Math.round(speed * STREAM_TICK_MS / 1000)));
      const chunk = targetChars.slice(revealedCount, revealedCount + step).join('');
      revealedCount += step;
      appendVisibleText(chunk);
      if (finalPayload && revealedCount >= total) {
        finalizeStream();
      }
    };

    const ensureRevealTimer = () => {
      if (!revealTimer && !finalized) {
        revealTimer = setInterval(tickReveal, STREAM_TICK_MS);
      }
    };

    const syncTarget = (text) => {
      receivedText = text;
      targetChars = Array.from(text);
    };

    try {
      const result = await askAIStream(updatedHistory, activeSessionId, {
        onDelta: (delta) => {
          if (!delta) return;
          hadDelta = true;
          syncTarget(receivedText + delta);
          ensureRevealTimer();
        },
      });
      finalPayload = result;

      if (!hadDelta || !receivedText) {
        // 权限确认等非生成型回复没有 token 流，直接显示完整结果。
        finalizeStream();
      } else if (result.answer.startsWith(receivedText)) {
        // 正常回答与已收流一致；生成并自动保存时，尾部确认文案追加到同一节奏中揭示。
        syncTarget(result.answer);
        ensureRevealTimer();
      } else {
        // 极少数后端合并结果与流式片段不一致时，以最终权威结果为准。
        finalizeStream();
      }
      await revealFinished;
    } catch (e) {
      if (!finalized) {
        finalized = true;
        stopRevealTimer();
        console.error(e);
        const errorText = "AI 思考时遇到了错误: " + e.message;
        setChatHistory(prev => {
          const next = [...prev];
          const last = next[next.length - 1];
          const partial = receivedText || (last?.role === 'assistant' && last.streaming ? last.content : '');
          const errorMessage = {
            role: 'assistant',
            content: partial ? `${partial}\n\n> ${errorText}` : errorText,
            references: [],
          };
          if (last?.role === 'assistant' && last.streaming) {
            next[next.length - 1] = errorMessage;
          } else {
            next.push(errorMessage);
          }
          return next;
        });
        setAskLoading(false);
        resolveReveal?.();
      }
    }
  };

  const loadChatSession = async (id) => {
    if (!id) {
      chatScrollPositionsRef.current.delete(0);
      setChatHistory([]);
      setCurrentSessionId(0);
      setViewMode('notes');
      return;
    }
    if (id === currentSessionId && chatHistory.length > 0) {
      setSelectedItem(null);
      setViewMode('chats');
      return;
    }
    shouldStickToBottomRef.current = true;
    chatScrollPositionsRef.current.delete(id);
    setLoading(true);
    setSelectedItem(null);
    setViewMode('chats');
    try {
      const messages = await getChatMessages(id);
      setChatHistory(messages.map(m => ({ role: m.role, content: m.content, references: m.references })));
      setCurrentSessionId(parseInt(id));
    } catch (e) {
      console.error(e);
    }
    setLoading(false);
  };




  const handleDelete = async (id, hard = false) => {
    if (hard && !window.confirm("决定永久销毁该碎片吗？此操作无法撤销。")) return;
    try {
      await deleteNote(id, hard);
      setSelectedItem(null);
      if (showTrash) loadTrashData();
      else executeSearch(query);
    } catch (e) {
      console.error(e);
    }
  };

  const handleRestore = async (id) => {
    try {
      await restoreNote(id);
      setSelectedItem(null);
      loadTrashData();
    } catch (e) {
      console.error(e);
    }
  };

  const handleUpload = async (e) => {
    const file = e.target.files?.[0];
    if (!file) return;

    setUploading(true);
    const formData = new FormData();
    formData.append("file", file);

    try {
      await uploadNote(formData);
      // 延迟重试刷新搜索结果以等待后端处理
      setTimeout(() => executeSearch(query), 3000);
      setTimeout(() => executeSearch(query), 12000);
    } catch (e) {
      alert("上传崩溃...");
      console.error(e);
    } finally {
      setUploading(false);
      e.target.value = null; // 重置文件输入，使同一文件可以重复上传
    }
  };

  const handleCreateNewNote = async () => {
    try {
      const newNote = await createTextNote("");
      setSelectedItem(newNote);
      executeSearch(query);
    } catch (e) {
      alert('新增文档失败...');
      console.error(e);
    }
  };

  // 计算内容变更比例，超过 50% 时触发重新摘要
  const calcChangeRatio = (original, edited) => {
    if (!original && !edited) return 0;
    if (!original) return 1;
    if (!edited) return 1;
    const maxLen = Math.max(original.length, edited.length);
    if (maxLen === 0) return 0;

    // 整体长度差异
    const lengthRatio = Math.abs(original.length - edited.length) / maxLen;

    // 多段采样：开头、中间、结尾各取一段，避免插入/删除导致全局错位
    const sampleSize = 100;
    const sections = [
      { start: 0, label: 'head' },
      { start: Math.floor(original.length * 0.4), label: 'mid' },
      { start: Math.max(0, original.length - sampleSize), label: 'tail' },
    ];

    let totalMatches = 0;
    let totalChecked = 0;

    for (const sec of sections) {
      const origSlice = original.slice(sec.start, sec.start + sampleSize);
      // 在编辑文本的对应区域搜索最佳匹配窗口（允许偏移）
      const searchStart = Math.max(0, sec.start - 50);
      const searchEnd = Math.min(edited.length, sec.start + sampleSize + 50);
      const searchWindow = edited.slice(searchStart, searchEnd);

      let bestMatch = 0;
      for (let offset = 0; offset <= searchWindow.length - origSlice.length; offset++) {
        if (offset < 0) continue;
        let matches = 0;
        for (let i = 0; i < origSlice.length; i++) {
          if (origSlice[i] === searchWindow[offset + i]) matches++;
        }
        if (matches > bestMatch) bestMatch = matches;
      }
      totalMatches += bestMatch;
      totalChecked += origSlice.length;
    }

    const similarity = totalMatches / totalChecked;
    // 变更比例 = 1 - 相似度，与长度差异取最大值
    return Math.max(lengthRatio, 1 - similarity);
  };

  const handleUpdateText = async (id, text, forceReanalyze = false) => {
    try {
      let reanalyze = forceReanalyze;
      if (!reanalyze) {
        const originalText = selectedItem?.ocr_text || '';
        reanalyze = calcChangeRatio(originalText, text) > 0.5;
      }
      await updateNoteText(id, text, reanalyze);
      setSelectedItem(prev => prev ? { ...prev, ocr_text: text } : null);
      if (showTrash) {
        loadTrashData();
      } else {
        executeSearch(query);
        if (reanalyze) {
          setTimeout(() => executeSearch(query), 3000);
          setTimeout(() => executeSearch(query), 12000);
        }
      }
    } catch (e) {
      alert('文本更新失败...');
      console.error(e);
    }
  };

  const handleUpdateStatus = async (id, status, comment = "") => {
    try {
      await updateNoteStatus(id, status, comment);
      setSelectedItem(prev => prev ? { ...prev, status, user_comment: comment } : null);
      if (showTrash) {
        loadTrashData();
      } else {
        executeSearch(query);
      }
    } catch (e) {
      alert('状态更新失败...');
      console.error(e);
    }
  };

  const toggleLabItem = (id) => {
    setLabBasket(prev => {
      if (prev.includes(id)) {
        return prev.filter(i => i !== id);
      }
      return [...prev, id];
    });
  };

  const removeFromLabItem = (id) => {
    setLabBasket(prev => prev.filter(i => i !== id));
  };


  if (isAuthChecking) {
    return (
      <div className="h-screen w-full flex items-center justify-center bg-base">
         <div className="w-10 h-10 border-4 border-primeAccent/20 border-t-primeAccent animate-spin rounded-full"></div>
      </div>
    );
  }

  if (!isLoggedIn) {
    return <LoginOverlay onLoginSuccess={() => setIsLoggedIn(true)} />;
  }

  return (
    <div className="h-[100dvh] w-full flex flex-col md:flex-row bg-main text-textPrimary overflow-hidden font-sans relative">
      <div className="order-last md:order-first z-[60] shrink-0 border-t md:border-t-0 md:border-r border-borderSubtle bg-sidebar">
        <NavRail 
          viewMode={viewMode}
          setViewMode={(mode) => {
            setViewMode(mode);
            setShowSettings(false);
          }}
          showTrash={showTrash}
          setShowTrash={(val) => {
            setShowTrash(val);
            setShowSettings(false);
          }}
          setShowSettings={setShowSettings}
          setSelectedItem={guardedSetSelectedItem}
          labBasket={labBasket}
        />
      </div>

      <div className="flex-1 flex flex-row relative overflow-hidden">
        {/* Sidebar */}
        <div className={`w-full md:w-[320px] xl:w-[360px] flex-shrink-0 flex-col border-r border-borderSubtle bg-modal relative z-50 transition-all ${
          (selectedItem || viewMode === 'image_gen' || viewMode === 'graph' || viewMode === 'lab' || (viewMode === 'chats' && chatHistory.length > 0)) ? 'hidden md:flex' : 'flex'
        }`}>
          <Sidebar
            searchOnlyWiki={searchOnlyWiki}
            setSearchOnlyWiki={setSearchOnlyWiki}
            viewMode={viewMode}
            setViewMode={setViewMode}
            showTrash={showTrash}
            setShowTrash={setShowTrash}
            query={query}
            setQuery={setQuery}
            handleSearch={(q, onlyWiki) => executeSearch(q, onlyWiki, 1)}
            loading={loading}
            results={results}
            total={total}
            hasMore={hasMore}
            handleLoadMore={handleLoadMore}
            selectedItem={selectedItem}
            setSelectedItem={guardedSetSelectedItem}
            uploading={uploading}
            handleUpload={handleUpload}
            handleTextSubmit={handleCreateNewNote}
            handleAskAI={executeAskAI}
            loadChatSession={loadChatSession}
            currentSessionId={currentSessionId}
            askLoading={askLoading}
            setShowSettings={setShowSettings}
            labBasket={labBasket}
            toggleLabItem={toggleLabItem}
            labPrompt={labPrompt}
            setLabPrompt={setLabPrompt}
            labGenerating={labGenerating}
            labWikiMode={labWikiMode}
            setLabWikiMode={setLabWikiMode}
            labSelectedWikiId={labSelectedWikiId}
            setLabSelectedWikiId={setLabSelectedWikiId}
            labArchiveChecked={labArchiveChecked}
            setLabArchiveChecked={setLabArchiveChecked}
            handleLabSynthesize={handleLabSynthesize}
          />
        </div>

        {/* 右侧面板 */}
        <div className={`flex-1 flex-col bg-base relative overflow-hidden ${
          (selectedItem || viewMode === 'image_gen' || viewMode === 'graph' || viewMode === 'lab' || (viewMode === 'chats' && chatHistory.length > 0)) ? 'flex w-full absolute inset-0 md:relative md:inset-auto z-50' : 'hidden md:flex'
        }`}>
          {selectedItem && selectedItem.type !== 'wiki' && (
            <div className="absolute inset-0 z-50 bg-base flex flex-col">
              <Detail
                item={selectedItem}
                showTrash={showTrash}
                handleRestore={handleRestore}
                handleDelete={handleDelete}
                setSelectedItem={guardedSetSelectedItem}
                setPreviewImage={setPreviewImage}
                handleUpdateText={handleUpdateText}
                handleUpdateStatus={handleUpdateStatus}
                onUnsavedChange={setHasUnsavedDetail}
                onSaveRef={detailSaveRef}
              />
            </div>
          )}

          {selectedItem && selectedItem.type === 'wiki' && (
            <div className="absolute inset-0 z-50 bg-base flex flex-col">
              <WikiView 
                selectedItem={selectedItem}
                onClose={() => guardedSetSelectedItem(null)} 
              />
            </div>
          )}

          {/* Global Graph Layer - Hidden or Shown based on viewMode to prevent Re-layout/Redraw */}
          <div className={`absolute inset-0 transition-opacity duration-300 ${viewMode === 'graph' && !selectedItem ? 'z-40 opacity-100 pointer-events-auto flex flex-col' : '-z-10 opacity-0 pointer-events-none'}`}>
             <GraphView 
                active={viewMode === 'graph' && !selectedItem}
                onNodeClick={guardedSetSelectedItem} 
                onClose={() => setViewMode('notes')} 
                data={cachedGraphData}
                onDataLoad={setCachedGraphData}
             />
          </div>

          {/* Knowledge Lab Layer */}
          <div className={`absolute inset-0 transition-opacity duration-300 ${viewMode === 'lab' && !selectedItem ? 'z-40 opacity-100 pointer-events-auto flex flex-col' : '-z-10 opacity-0 pointer-events-none'}`}>
             <LabView 
                basket={labBasket}
                allNotes={results}
                onClose={() => setViewMode('notes')}
                removeFromBasket={removeFromLabItem}
                prompt={labPrompt}
                setPrompt={setLabPrompt}
                generating={labGenerating}
                result={labResult}
                setResult={setLabResult}
                error={labError}
                setError={setLabError}
                wikiMode={labWikiMode}
                selectedWikiId={labSelectedWikiId}
                archiveChecked={labArchiveChecked}
                setArchiveChecked={setLabArchiveChecked}
                handleSynthesize={handleLabSynthesize}
                handleSave={handleLabSave}
             />
          </div>

          {/* Image Generation Layer */}
          <div className={`absolute inset-0 transition-opacity duration-300 ${viewMode === 'image_gen' && !selectedItem ? 'z-40 opacity-100 pointer-events-auto flex flex-col' : '-z-10 opacity-0 pointer-events-none'}`}>
             <ImageGenView active={viewMode === 'image_gen' && !selectedItem} />
          </div>

          {viewMode !== 'graph' && viewMode !== 'image_gen' && (
            chatHistory.length > 0 && viewMode === 'chats' ? (
              <div className="relative w-full h-full flex flex-col overflow-hidden bg-sidebar">
                {/* 顶栏 */}
                <div className="flex items-center justify-between px-4 md:px-10 py-4 md:py-5 border-b bg-bgSubtle border-borderSubtle backdrop-blur shrink-0 z-20">
                  <div className="flex items-center gap-2 md:gap-3">
                    <button onClick={() => { setChatHistory([]); setCurrentSessionId(0); }} className="md:hidden mr-2 text-textTertiary hover:text-white">
                       <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="m15 18-6-6 6-6"/></svg>
                    </button>
                    <div className="w-8 h-8 rounded-full bg-primeAccent/20 flex items-center justify-center border border-primeAccent/30">
                      <span className="text-sm">🤖</span>
                    </div>
                    <h2 className={`text-base md:text-lg tracking-widest text-primeAccent/90 uppercase`}>Insight Engine</h2>
                  </div>
                  <button
                    onClick={() => {
                      setChatHistory([]);
                      setCurrentSessionId(0);
                    }}
                    className="hidden md:block text-[11px] font-mono transition-colors text-textTertiary hover:text-textPrimary"
                  >
                    CLOSE SESSION [ESC]
                  </button>
                </div>

                {/* 对话流 */}
                <div
                  ref={chatScrollRef}
                  onScroll={handleChatScroll}
                  className="flex-1 overflow-y-auto custom-scrollbar px-4 pt-4 pb-20 md:px-10 md:pt-7 md:pb-24"
                >
                  <div className="max-w-6xl mx-auto flex flex-col gap-6 md:gap-8">
                    {chatHistory.map((chat, idx) => {
                      const isConfirmMessage = chat.role === 'assistant' && chat.content.includes('需要确认：工具');
                      const isUserConfirm = chat.role === 'user' && (chat.content.startsWith('[[confirm:') || chat.content.startsWith('[[session_confirm:'));
                      
                      return (
                        <div key={idx} className={`flex flex-col ${chat.role === 'user' ? 'items-end' : 'items-start'} ${isConfirmMessage || isUserConfirm || (chat.references && chat.references.length > 0) ? 'w-full' : ''}`}>
                          <div className={isConfirmMessage || isUserConfirm
                            ? 'w-full'
                            : `rounded-2xl px-4 py-2 leading-relaxed text-[14px] shadow-sm chat-bubble-content ${chat.role === 'user'
                              ? 'bg-primeAccent/10 border border-primeAccent/20 text-primeAccent rounded-tr-none min-w-[20px] max-w-[80%]'
                              : `bg-card border border-borderSubtle text-textSecondary rounded-tl-none ${chat.references && chat.references.length > 0 ? 'w-full' : 'max-w-[90%]'}`
                              }`
                            }>
                            {isConfirmMessage ? (
                              <PermissionConfirmCard 
                                content={chat.content}
                                onConfirm={() => {
                                  const toolMatch = chat.content.match(/工具\s+(\w+)\s+属于/);
                                  const tool = toolMatch ? toolMatch[1] : 'generate';
                                  executeAskAI(`[[confirm:${tool}]]`);
                                }}
                                onSessionConfirm={() => {
                                  const toolMatch = chat.content.match(/工具\s+(\w+)\s+属于/);
                                  const tool = toolMatch ? toolMatch[1] : 'generate';
                                  executeAskAI(`[[session_confirm:${tool}]]`);
                                }}
                                onDeny={() => {
                                  setChatHistory([]);
                                  setCurrentSessionId(0);
                                }}
                              />
                            ) : isUserConfirm ? (
                              <UserConfirmCard content={chat.content} />
                            ) : (
                              <>
                                <MarkdownRenderer content={chat.content} references={chat.references} streaming={chat.streaming} />
                                {chat.references && chat.references.length > 0 && (
                                  <CitationsSection 
                                    references={chat.references} 
                                    onSelectRef={guardedSetSelectedItem} 
                                  />
                                )}
                              </>
                            )}
                          </div>
                        </div>
                      );
                    })}

                    {askLoading && !(chatHistory[chatHistory.length - 1]?.role === 'assistant' && chatHistory[chatHistory.length - 1]?.streaming) && (
                      <div className="flex items-start">
                        <div className="border rounded-2xl rounded-tl-none px-6 py-4 animate-pulse bg-bgSubtle border-borderSubtle">
                          <div className="flex gap-1.5 items-center">
                            <div className="w-1.5 h-1.5 rounded-full bg-primeAccent/40"></div>
                            <div className="w-1.5 h-1.5 rounded-full bg-primeAccent/40"></div>
                            <div className="w-1.5 h-1.5 rounded-full bg-primeAccent/40"></div>
                          </div>
                        </div>
                      </div>
                    )}
                  </div>
                </div>

                {/* 底部追问输入框：悬浮于内容流之上，不占据独立底栏高度 */}
                <div className="pointer-events-none absolute inset-x-0 bottom-0 z-30 bg-gradient-to-t from-sidebar via-sidebar/90 to-transparent px-4 pb-4 pt-4 md:px-10 md:pb-5">
                  <div className="max-w-6xl mx-auto relative pointer-events-auto">
                    <MentionInput
                      value={followUpInput}
                      onChange={setFollowUpInput}
                      onSubmit={(text) => {
                        executeAskAI(text);
                        setFollowUpInput('');
                      }}
                      placeholder="继续追问 AI…  输入 / 调用工具，@ 引用笔记"
                      disabled={askLoading}
                      className="w-full chat-composer-input rounded-2xl px-4 py-3 md:px-5 text-sm text-textPrimary"
                    />
                  </div>
                </div>
              </div>
            ) : !selectedItem ? (
              <EmptyState
                onAsk={executeAskAI}
                onItemClick={guardedSetSelectedItem}
                serendipityData={serendipityData}
                setSerendipityData={setSerendipityData}
                labBasket={labBasket}
                toggleLabItem={toggleLabItem}
              />
            ) : null
          )}
        </div>
      </div>
      <Lightbox src={previewImage} onClose={() => setPreviewImage(null)} />
      {showSettings && <SettingsModal initialTab={settingsTab} onClose={() => { setShowSettings(false); setSettingsTab(null); }} />}
      {showSaveConfirm && (
        <SaveConfirmModal
          isSaving={isConfirmSaving}
          onSave={() => {
            setIsConfirmSaving(true);
            // Detail 内部维护了 editValue，通过 ref 调用保存
            if (detailSaveRef.current) {
              detailSaveRef.current().then(() => {
                setIsConfirmSaving(false);
                setShowSaveConfirm(false);
                setHasUnsavedDetail(false);
                if (pendingRouteUrl) {
                  window.history.pushState(null, '', pendingRouteUrl);
                  parseUrlToState();
                  setPendingRouteUrl(null);
                } else {
                  setSelectedItem(pendingSelectItem);
                }
              }).catch(() => {
                setIsConfirmSaving(false);
              });
            } else {
              setIsConfirmSaving(false);
              setShowSaveConfirm(false);
              setHasUnsavedDetail(false);
              if (pendingRouteUrl) {
                window.history.pushState(null, '', pendingRouteUrl);
                parseUrlToState();
                setPendingRouteUrl(null);
              } else {
                setSelectedItem(pendingSelectItem);
              }
            }
          }}
          onDiscard={() => {
            setShowSaveConfirm(false);
            setHasUnsavedDetail(false);
            if (pendingRouteUrl) {
              window.history.pushState(null, '', pendingRouteUrl);
              parseUrlToState();
              setPendingRouteUrl(null);
            } else {
              setSelectedItem(pendingSelectItem);
            }
          }}
          onCancel={() => {
            setShowSaveConfirm(false);
            setPendingSelectItem(null);
            setPendingRouteUrl(null);
          }}
        />
      )}
      <LinkPreviewPortal 
        visible={previewVisible}
        loading={previewLoading}
        data={previewData}
        coords={previewCoords}
        onMouseEnter={onCardMouseEnter}
        onMouseLeave={onCardMouseLeave}
      />
      <WikiPrompt />
      <ToastContainer />
    </div>
  );
}

// 外层 App 组件，提供 ToastProvider
function App() {
  const urlPath = window.location.pathname;
  const isShare = urlPath.startsWith('/s/');
  const shareId = isShare ? urlPath.split('/')[2] : null;

  return (
    <ToastProvider>
      {isShare ? <PublicSharePage shareId={shareId} /> : <AppContent />}
    </ToastProvider>
  );
}

export default App;

// 琥珀色玻璃磨砂权限确认卡片组件
function PermissionConfirmCard({ content, onConfirm, onSessionConfirm, onDeny }) {
  const toolMatch = content.match(/工具\s+(\w+)\s+属于/);
  const descMatch = content.match(/工具描述：([\s\S]*)$/);

  const tool = toolMatch ? toolMatch[1] : 'unknown';
  const desc = descMatch ? descMatch[1].trim() : '此操作涉及敏感生成，请确认。';

  const toolNames = {
    'generate': 'AI 内容生成',
    'save_note': '笔记保存',
    'compare': '文档交叉分析'
  };

  const displayName = toolNames[tool] || tool;

  return (
    <div className="my-1.5 p-2 px-3 rounded-xl border border-amber-300/60 bg-amber-50/20 w-full flex flex-col md:flex-row md:items-center justify-between gap-3 text-[12px] animate-in fade-in slide-in-from-top-1 duration-150 shadow-sm">
      <div className="flex items-center gap-2 min-w-0">
        <span className="flex items-center justify-center text-amber-600 shrink-0">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>
        </span>
        <div className="flex flex-wrap items-center gap-1.5 min-w-0">
          <span className="font-bold text-amber-800 shrink-0">确认：{displayName}</span>
          <span className="text-zinc-300 shrink-0">|</span>
          <span className="text-zinc-500 truncate font-mono text-[11px]">{desc}</span>
        </div>
      </div>
      <div className="flex items-center gap-1.5 shrink-0 self-end md:self-auto">
        <button
          onClick={onConfirm}
          className="h-7 px-2.5 rounded-lg text-[11px] font-bold border border-amber-400/30 bg-white hover:bg-amber-50 text-amber-700 active:scale-[0.96] transition-all flex items-center justify-center gap-1"
        >
          仅这次
        </button>
        <button
          onClick={onSessionConfirm}
          className="h-7 px-2.5 rounded-lg text-[11px] font-bold bg-amber-500 hover:bg-amber-600 text-white shadow-sm active:scale-[0.96] transition-all flex items-center justify-center gap-1"
        >
          本会话允许
        </button>
        <button
          onClick={onDeny}
          className="h-7 px-2.5 rounded-lg text-[11px] font-medium bg-zinc-100 hover:bg-zinc-200/80 active:scale-[0.96] text-zinc-600 transition-all flex items-center justify-center"
        >
          拒绝
        </button>
      </div>
    </div>
  );
}

// 绿色安全授权徽章日志条组件
function UserConfirmCard({ content }) {
  const isSession = content.includes('session_confirm');
  const toolMatch = content.match(/\[\[(?:session_)?confirm:(\w+)\]\]/);
  const tool = toolMatch ? toolMatch[1] : 'unknown';

  const toolNames = {
    'generate': 'AI 内容生成',
    'save_note': '笔记保存',
    'compare': '文档交叉分析'
  };

  const displayName = toolNames[tool] || tool;

  return (
    <div className="my-1.5 p-2 px-3 rounded-xl border border-emerald-200 bg-emerald-50/20 w-full flex items-center justify-between text-[11px] animate-in fade-in duration-150 shadow-sm">
      <div className="flex items-center gap-2">
        <span className="flex items-center justify-center text-emerald-600 shrink-0">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round"><polyline points="20 6 9 17 4 12"/></svg>
        </span>
        <div className="flex items-center gap-1.5">
          <span className="font-bold text-emerald-800">安全授权：已允许调用【{displayName}】</span>
          <span className="text-emerald-300">|</span>
          <span className="text-emerald-600 font-medium">{isSession ? '本会话永久允许' : '本次允许'}</span>
        </div>
      </div>
      <div className="text-[10px] text-emerald-500/80 font-mono tracking-wider shrink-0">
        SECURE AUTHORIZED
      </div>
    </div>
  );
}
