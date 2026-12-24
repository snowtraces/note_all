export const MENTION_TOOLS = [
  { id: 'search', title: '搜索', desc: '在知识库中检索相关文档' },
  { id: 'summarize', title: '总结', desc: '对当前内容进行深度摘要' },
  { id: 'save_note', title: '保存笔记', desc: '将当前对话保存为永久笔记' },
  { id: 'compare', title: '对比', desc: '对比多个文档的差异' },
  { id: 'generate', title: '生成', desc: '基于上下文创作新内容' },
  { id: 'analyze', title: '分析', desc: '分析文档间的逻辑关联' },
  { id: 'sql_query', title: '数据查询', desc: '统计、筛选知识库中的文章' },
];

export const getMentionToolTitle = (id) => (
  MENTION_TOOLS.find(tool => tool.id === id)?.title || id
);
