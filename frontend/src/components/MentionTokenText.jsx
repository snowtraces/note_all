import React from 'react';
import { getMentionToolTitle } from '../constants/mentionTools';

export const MENTION_TOKEN_PATTERN = /\[\[(tool:[a-zA-Z0-9_]+|note:\d+\|[^\]]+)\]\]/g;

export const parseMentionToken = (raw) => {
  if (raw.startsWith('tool:')) {
    const id = raw.slice('tool:'.length);
    return {
      raw,
      isTool: true,
      label: `🛠️ ${getMentionToolTitle(id)}`,
    };
  }
  const [, title = ''] = raw.match(/^note:\d+\|([\s\S]*)$/) || [];
  return {
    raw,
    isTool: false,
    label: `📄 ${title}`,
  };
};

export const splitMentionTokens = (text = '') => {
  const parts = [];
  const regex = new RegExp(MENTION_TOKEN_PATTERN.source, 'g');
  let lastIndex = 0;
  let match;
  while ((match = regex.exec(text)) !== null) {
    if (match.index > lastIndex) {
      parts.push({ type: 'text', text: text.slice(lastIndex, match.index) });
    }
    parts.push({ type: 'token', ...parseMentionToken(match[1]) });
    lastIndex = match.index + match[0].length;
  }
  if (lastIndex < text.length) {
    parts.push({ type: 'text', text: text.slice(lastIndex) });
  }
  return parts;
};

/**
 * 将消息中的 [[tool:search]] / [[note:id|title]] 渲染为胶囊，而不是暴露原始标记。
 */
export default function MentionTokenText({ text = '', className = '' }) {
  const parts = splitMentionTokens(text);
  return (
    <span className={className}>
      {parts.map((part, index) => (
        part.type === 'token' ? (
          <span
            key={`${part.raw}-${index}`}
            className={`mention-chip mention-chip--static${part.isTool ? ' mention-chip--tool' : ''}`}
          >
            {part.label}
          </span>
        ) : (
          <React.Fragment key={index}>{part.text}</React.Fragment>
        )
      ))}
    </span>
  );
}
