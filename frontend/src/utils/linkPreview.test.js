import test from 'node:test';
import assert from 'node:assert/strict';
import { buildInternalNotePreview, cleanTextSnippet, formatFriendlyTime } from './linkPreview.js';

test('站内预览按后端蛇形字段展示标题、摘要、标签和时间', () => {
  const updatedAt = new Date(Date.now() - 10 * 60 * 1000).toISOString();
  const preview = buildInternalNotePreview({
    id: 42,
    original_name: '提示词写作技巧：代入角色让AI说人话',
    ai_title: '提示词写作技巧：代入角色让AI说人话 - 豆包',
    ai_summary: '用角色代入法优化提示词，让模型输出更自然的口语表达。',
    ocr_text: '# 角色代入法',
    updated_at: updatedAt,
    is_wiki: false,
  }, '/notes/42');

  assert.equal(preview.type, 'internal');
  assert.equal(preview.id, 42);
  assert.equal(preview.url, '/notes/42');
  assert.equal(preview.title, '提示词写作技巧：代入角色让AI说人话 - 豆包');
  assert.equal(preview.summary, '用角色代入法优化提示词，让模型输出更自然的口语表达。');
  assert.equal(preview.folder, '站内笔记');
  assert.equal(preview.updatedAt, '10 分钟前');
});

test('无摘要时回退到清洗后的正文，不再显示 undefined 面包屑', () => {
  const preview = buildInternalNotePreview({
    id: 7,
    original_name: '无标题笔记',
    ocr_text: '# 标题\n![图](https://example.com/a.png) **加粗** [[note:1|引用]]',
    is_wiki: true,
  }, '/notes/7');

  assert.equal(preview.title, '无标题笔记');
  assert.equal(preview.summary, '标题 加粗 引用');
  assert.equal(preview.folder, 'Wiki 知识库');
});

test('无数据时提供安全占位，兼容旧版驼峰字段', () => {
  assert.deepEqual(buildInternalNotePreview({}, '/notes/9'), {
    type: 'internal',
    id: '9',
    url: '/notes/9',
    title: '无标题笔记',
    summary: '无摘要内容。',
    folder: '站内笔记',
    updatedAt: '刚刚',
  });

  const legacy = buildInternalNotePreview({
    id: 3,
    Title: '旧字段标题',
    Summary: '旧字段摘要',
    FolderL1: '技术',
    FolderL2: 'AI',
    UpdatedAt: '2026-12-24T08:59:30.000Z',
  }, '/notes/3');
  assert.equal(legacy.title, '旧字段标题');
  assert.equal(legacy.summary, '旧字段摘要');
  assert.equal(legacy.folder, '技术 / AI');
});

test('时间格式化与文本清洗保持稳定', () => {
  const now = new Date('2026-12-24T09:00:00.000Z');
  assert.equal(formatFriendlyTime('', now), '刚刚');
  assert.equal(formatFriendlyTime('invalid-date', now), '未知时间');
  assert.equal(formatFriendlyTime('2026-12-24T08:30:00.000Z', now), '30 分钟前');
  assert.equal(cleanTextSnippet('x'.repeat(160)).length, 153);
});
