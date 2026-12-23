import React, { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react';
import MentionMenu from './MentionMenu';
import { MENTION_TOKEN_PATTERN, parseMentionToken } from './MentionTokenText';

const normalizeSerializedText = (text) => text.replace(/\u00a0/g, ' ');

const nodeSerializedLength = (node) => {
  if (!node) return 0;
  if (node.nodeType === Node.TEXT_NODE) {
    return normalizeSerializedText(node.nodeValue || '').length;
  }
  if (node.nodeType !== Node.ELEMENT_NODE) return 0;
  if (node.dataset?.token) return node.dataset.token.length + 4;
  if (node.tagName === 'BR') return 1;
  let total = 0;
  for (const child of Array.from(node.childNodes)) total += nodeSerializedLength(child);
  return total;
};

const serializeEditor = (root) => {
  if (!root) return '';
  let output = '';
  const walk = (node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      output += normalizeSerializedText(node.nodeValue || '');
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return;
    if (node.dataset?.token) {
      output += `[[${node.dataset.token}]]`;
      return;
    }
    if (node.tagName === 'BR') {
      output += '\n';
      return;
    }
    for (const child of Array.from(node.childNodes)) walk(child);
  };
  walk(root);
  return output;
};

const getCaretSerializedOffset = (root) => {
  const selection = window.getSelection();
  if (!root || !selection || selection.rangeCount === 0) return serializeEditor(root).length;
  const anchorNode = selection.anchorNode;
  if (!anchorNode || !root.contains(anchorNode)) return serializeEditor(root).length;

  let offset = 0;
  let found = false;
  const walk = (node) => {
    if (found) return;
    if (node === anchorNode) {
      if (node.nodeType === Node.TEXT_NODE) {
        offset += Math.min(selection.anchorOffset, node.nodeValue.length);
        found = true;
        return;
      }
      if (node.nodeType === Node.ELEMENT_NODE) {
        if (node.dataset?.token) {
          if (selection.anchorOffset > 0) offset += nodeSerializedLength(node);
          found = true;
          return;
        }
        const count = Math.min(selection.anchorOffset, node.childNodes.length);
        for (let i = 0; i < count; i++) offset += nodeSerializedLength(node.childNodes[i]);
        found = true;
        return;
      }
    }
    if (node.nodeType === Node.TEXT_NODE) {
      offset += nodeSerializedLength(node);
      return;
    }
    if (node.nodeType === Node.ELEMENT_NODE) {
      if (node.dataset?.token) {
        offset += nodeSerializedLength(node);
        return;
      }
      for (const child of Array.from(node.childNodes)) {
        walk(child);
        if (found) return;
      }
    }
  };
  walk(root);
  return offset;
};

const placeCaretAtSerializedOffset = (root, targetOffset) => {
  if (!root) return;
  const selection = window.getSelection();
  if (!selection) return;
  const range = document.createRange();
  let remaining = Math.max(0, targetOffset);
  let position = null;

  const findPosition = (node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      const length = normalizeSerializedText(node.nodeValue || '').length;
      if (remaining <= length) return { node, offset: remaining };
      remaining -= length;
      return null;
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return null;
    if (node.dataset?.token) {
      const length = nodeSerializedLength(node);
      if (remaining <= 0) {
        const parent = node.parentNode;
        return { node: parent, offset: Array.prototype.indexOf.call(parent.childNodes, node) };
      }
      if (remaining < length) {
        const parent = node.parentNode;
        return { node: parent, offset: Array.prototype.indexOf.call(parent.childNodes, node) + 1 };
      }
      remaining -= length;
      return null;
    }
    for (const child of Array.from(node.childNodes)) {
      const found = findPosition(child);
      if (found) return found;
    }
    return null;
  };

  position = findPosition(root);
  if (position && position.node) {
    range.setStart(position.node, position.offset);
  } else {
    range.selectNodeContents(root);
  }
  range.collapse(true);
  selection.removeAllRanges();
  selection.addRange(range);
};

const renderEditorValue = (root, value) => {
  if (!root) return;
  const fragment = document.createDocumentFragment();
  const regex = new RegExp(MENTION_TOKEN_PATTERN.source, 'g');
  let lastIndex = 0;
  let match;
  while ((match = regex.exec(value)) !== null) {
    if (match.index > lastIndex) {
      fragment.appendChild(document.createTextNode(value.slice(lastIndex, match.index)));
    }
    const token = parseMentionToken(match[1]);
    const chip = document.createElement('span');
    chip.dataset.token = token.raw;
    chip.contentEditable = 'false';
    chip.className = `mention-chip mention-chip--editable${token.isTool ? ' mention-chip--tool' : ''}`;
    chip.textContent = token.label;
    fragment.appendChild(chip);
    lastIndex = match.index + match[0].length;
  }
  if (lastIndex < value.length) {
    fragment.appendChild(document.createTextNode(value.slice(lastIndex)));
  }
  root.replaceChildren(fragment);
};

const MentionInput = forwardRef(function MentionInput({
  value = '',
  onChange,
  onSubmit,
  placeholder = '',
  className = '',
  disabled = false,
  menuAnchorRef = null,
  ariaLabel,
}, ref) {
  const rootRef = useRef(null);
  const composingRef = useRef(false);
  const [mention, setMention] = useState(null);
  useImperativeHandle(ref, () => rootRef.current, []);

  const updateMentionFromValue = useCallback((serialized, caret) => {
    const beforeCaret = serialized.slice(0, Math.max(0, caret));
    const matched = beforeCaret.match(/(^|\s)([/@])([^\s]*)$/);
    if (!matched) {
      setMention(prev => (prev ? null : prev));
      return;
    }
    const type = matched[2];
    const query = matched[3];
    setMention({
      type,
      query,
      triggerIndex: caret - query.length - 1,
    });
  }, []);

  const emitDomChange = useCallback((forcedCaret = null) => {
    const root = rootRef.current;
    if (!root) return;
    let serialized = serializeEditor(root);
    if (serialized === '') {
      root.replaceChildren();
    }
    const caret = forcedCaret === null ? getCaretSerializedOffset(root) : forcedCaret;
    onChange?.(serialized);
    updateMentionFromValue(serialized, caret);
  }, [onChange, updateMentionFromValue]);

  // 仅当外部值确实与 DOM 不一致时重建，避免每次受控更新都打断光标。
  useEffect(() => {
    const root = rootRef.current;
    if (!root || composingRef.current) return;
    if (disabled) {
      setMention(null);
      return;
    }
    const currentValue = serializeEditor(root);
    if (currentValue !== value) {
      renderEditorValue(root, value);
      setMention(null);
      if (document.activeElement === root) {
        placeCaretAtSerializedOffset(root, value.length);
      }
    }
  }, [value, disabled]);

  const insertMention = useCallback((item) => {
    const root = rootRef.current;
    if (!root || !mention) return;
    const currentValue = serializeEditor(root);
    const caret = getCaretSerializedOffset(root);
    const sanitizedTitle = String(item.title || '')
      .replace(/\|/g, ' ')
      .replace(/\]/g, '');
    const rawToken = mention.type === '/'
      ? `tool:${item.id}`
      : `note:${item.id}|${sanitizedTitle}`;
    const insertedText = `[[${rawToken}]] `;
    const newValue = currentValue.slice(0, mention.triggerIndex) + insertedText + currentValue.slice(caret);

    renderEditorValue(root, newValue);
    root.focus();
    placeCaretAtSerializedOffset(root, mention.triggerIndex + insertedText.length);
    setMention(null);
    onChange?.(newValue);
  }, [mention, onChange]);

  const removeAdjacentToken = (direction) => {
    const root = rootRef.current;
    const selection = window.getSelection();
    if (!root || !selection || selection.rangeCount === 0 || !selection.isCollapsed) return false;
    const { anchorNode, anchorOffset } = selection;
    let tokenNode = null;

    if (anchorNode.nodeType === Node.TEXT_NODE) {
      if (direction === 'backward' && anchorOffset === 0) {
        tokenNode = anchorNode.previousSibling;
      } else if (direction === 'forward' && anchorOffset === anchorNode.nodeValue.length) {
        tokenNode = anchorNode.nextSibling;
      }
    } else if (anchorNode.nodeType === Node.ELEMENT_NODE) {
      tokenNode = direction === 'backward'
        ? anchorNode.childNodes[anchorOffset - 1]
        : anchorNode.childNodes[anchorOffset];
    }
    if (!tokenNode?.dataset?.token) return false;

    const oldCaret = getCaretSerializedOffset(root);
    const removedLength = nodeSerializedLength(tokenNode);
    tokenNode.remove();
    const newCaret = direction === 'backward' ? Math.max(0, oldCaret - removedLength) : oldCaret;
    placeCaretAtSerializedOffset(root, newCaret);
    emitDomChange(newCaret);
    return true;
  };

  const handleKeyDown = (e) => {
    if (disabled) return;
    if (e.nativeEvent?.isComposing || e.keyCode === 229) return;
    if (e.key === 'Backspace' && removeAdjacentToken('backward')) {
      e.preventDefault();
      return;
    }
    if (e.key === 'Delete' && removeAdjacentToken('forward')) {
      e.preventDefault();
      return;
    }
    if (e.key === 'Escape') {
      setMention(null);
      return;
    }
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      // 联想菜单打开时由 MentionMenu 接管回车；无候选时也不能误发送半截 /@ 查询。
      if (mention) {
        e.preventDefault();
        return;
      }
      e.preventDefault();
      const serialized = serializeEditor(rootRef.current).trim();
      if (serialized) onSubmit?.(serialized);
    }
  };

  const handlePaste = (e) => {
    if (disabled) return;
    e.preventDefault();
    const pasted = (e.clipboardData?.getData('text/plain') || '').replace(/\s+/g, ' ');
    if (!pasted) return;
    const selection = window.getSelection();
    if (!selection || selection.rangeCount === 0) return;
    const range = selection.getRangeAt(0);
    range.deleteContents();
    const textNode = document.createTextNode(pasted);
    range.insertNode(textNode);
    range.setStartAfter(textNode);
    range.collapse(true);
    selection.removeAllRanges();
    selection.addRange(range);
    emitDomChange();
  };

  const anchorRef = menuAnchorRef || rootRef;

  return (
    <>
      <div
        ref={rootRef}
        role="textbox"
        aria-label={ariaLabel || placeholder}
        aria-multiline="false"
        aria-disabled={disabled}
        contentEditable={!disabled}
        suppressContentEditableWarning
        data-placeholder={placeholder}
        className={`mention-input ${className}${disabled ? ' mention-input--disabled' : ''}`}
        onInput={() => { if (!composingRef.current) emitDomChange(); }}
        onCompositionStart={() => { composingRef.current = true; }}
        onCompositionEnd={() => { composingRef.current = false; emitDomChange(); }}
        onKeyDown={handleKeyDown}
        onPaste={handlePaste}
        onDrop={(e) => e.preventDefault()}
      />
      {mention && !disabled && (
        <MentionMenu
          anchorRef={anchorRef}
          triggerChar={mention.type}
          searchText={mention.query}
          onSelect={insertMention}
          onClose={() => setMention(null)}
        />
      )}
    </>
  );
});

export default MentionInput;
