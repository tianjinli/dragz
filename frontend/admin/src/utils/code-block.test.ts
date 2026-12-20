import { describe, expect, it } from 'vitest';
import type { GlobalToken } from 'antd';
import { jsonBlockStyle } from './code-block';

const token = {
  paddingSM: 12,
  borderRadius: 6,
  colorFillQuaternary: 'rgba(0,0,0,0.02)',
  colorText: '#171717',
  fontSizeSM: 12,
  lineHeightSM: 1.6,
} as unknown as GlobalToken;

describe('jsonBlockStyle', () => {
  it('styles the block from antd theme tokens, never hardcoded colors', () => {
    expect(jsonBlockStyle(token)).toEqual({
      margin: 0,
      padding: 12,
      borderRadius: 6,
      background: 'rgba(0,0,0,0.02)',
      color: '#171717',
      fontSize: 12,
      lineHeight: 1.6,
      maxHeight: 240,
      overflow: 'auto',
      whiteSpace: 'pre-wrap',
      wordBreak: 'break-word',
    });
  });
});
