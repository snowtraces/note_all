/**
 * 格式化 ISO 日期为相对可读的友好时间 (例如 2小时前)
 */
export function formatFriendlyTime(isoString, now = new Date()) {
  if (!isoString) return '刚刚';
  try {
    const date = new Date(isoString);
    if (Number.isNaN(date.getTime())) return '未知时间';
    const diffMs = now - date;
    const diffMin = Math.floor(diffMs / 60000);
    const diffHrs = Math.floor(diffMin / 60);
    const diffDays = Math.floor(diffHrs / 24);

    if (diffMin < 1) return '刚刚';
    if (diffMin < 60) return `${diffMin} 分钟前`;
    if (diffHrs < 24) return `${diffHrs} 小时前`;
    if (diffDays < 30) return `${diffDays} 天前`;
    return date.toLocaleDateString('zh-CN', { year: 'numeric', month: 'short', day: 'numeric' });
  } catch (e) {
    return '未知时间';
  }
}

/**
 * 兜底纯净文本抽取：清洗原始 Markdown 中的语法，提炼 150 字干净大纲
 */
export function cleanTextSnippet(markdown, maxLength = 150) {
  if (!markdown) return '';
  let text = String(markdown);

  // 1. 去除图片格式 ![alt](url)
  text = text.replace(/!\[.*?\]\(.*?\)/g, '');
  // 2. 将链接 [text](url) 替换为 text
  text = text.replace(/\[(.*?)\]\(.*?\)/g, '$1');
  // 3. 将双链笔记 [[note:id|title]] 替换为 title，[[tool:id]] 替换为 id
  text = text.replace(/\[\[note:\d+\|(.*?)\]\]/g, '$1');
  text = text.replace(/\[\[tool:(.*?)\]\]/g, '$1');
  // 4. 去除 Markdown 标题符号
  text = text.replace(/^(#+)\s+/gm, '');
  // 5. 去除 Markdown 粗体/斜体/删除线 (*, **, _, ~)
  text = text.replace(/(\*\*|\*|~~|_|`)/g, '');
  // 6. 折叠多余空白和空行
  text = text.replace(/\s+/g, ' ').trim();

  if (text.length > maxLength) {
    return text.substring(0, maxLength) + '...';
  }
  return text;
}

/**
 * 将后端 GET /api/note/:id 返回的蛇形字段映射为站内预览卡片数据。
 * 后端 NoteItem 使用 original_name / ai_title / ai_summary / ocr_text / updated_at。
 */
export function buildInternalNotePreview(note, href) {
  const source = note || {};
  const noteId = source.id;
  const title = source.ai_title || source.original_name || source.title || source.Title || '无标题笔记';
  const summary = source.ai_summary
    || source.Summary
    || cleanTextSnippet(source.ocr_text || source.ocrText || source.content || source.Content)
    || '无摘要内容。';
  const folderParts = [
    source.folder_l1 || source.folderL1 || source.FolderL1,
    source.folder_l2 || source.folderL2 || source.FolderL2,
  ]
    .filter(Boolean);
  const folder = folderParts.length > 0
    ? folderParts.join(' / ')
    : (source.is_wiki ? 'Wiki 知识库' : '站内笔记');

  return {
    type: 'internal',
    id: noteId ?? (href ? href.split('/')[2] : undefined),
    url: href || (noteId ? `/notes/${noteId}` : '#'),
    title,
    summary,
    folder,
    updatedAt: formatFriendlyTime(source.updated_at || source.updatedAt || source.created_at),
  };
}
