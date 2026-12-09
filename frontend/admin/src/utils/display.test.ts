import { describe, expect, it } from 'vitest';
import { displayText, EMPTY_CELL } from './display';

describe('displayText', () => {
  it('renders missing values as an em dash', () => {
    expect(displayText(null)).toBe(EMPTY_CELL);
    expect(displayText(undefined)).toBe(EMPTY_CELL);
    expect(displayText('')).toBe(EMPTY_CELL);
  });

  it('stringifies present values', () => {
    expect(displayText('Acme')).toBe('Acme');
    expect(displayText(0)).toBe('0');
    expect(displayText(false)).toBe('false');
  });
});
