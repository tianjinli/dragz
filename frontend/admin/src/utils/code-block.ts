import type { GlobalToken } from 'antd';

/**
 * Shared styling for read-only code/JSON blocks (audit snapshots, mail body
 * previews). Kept in one place so every detail drawer renders blocks the
 * same way; colours come from the antd theme, never hardcoded.
 */
export function jsonBlockStyle(token: GlobalToken) {
  return {
    margin: 0,
    padding: token.paddingSM,
    borderRadius: token.borderRadius,
    background: token.colorFillQuaternary,
    color: token.colorText,
    fontSize: token.fontSizeSM,
    lineHeight: token.lineHeightSM,
    maxHeight: 240,
    overflow: 'auto' as const,
    whiteSpace: 'pre-wrap' as const,
    wordBreak: 'break-word' as const,
  };
}
