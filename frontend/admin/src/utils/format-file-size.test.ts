import { describe, expect, it } from 'vitest';
import { formatFileSize } from './format-file-size';

describe('formatFileSize', () => {
  it('keeps bytes up to 1024 in B', () => {
    expect(formatFileSize(0)).toBe('0 B');
    expect(formatFileSize(512)).toBe('512 B');
    expect(formatFileSize(1024)).toBe('1024 B');
  });

  it('steps up to KB / MB / GB past 1024', () => {
    expect(formatFileSize(1025)).toBe('1 KB');
    expect(formatFileSize(1536)).toBe('1.5 KB');
    expect(formatFileSize(1024 * 1024)).toBe('1024 KB');
    expect(formatFileSize(1024 * 1024 + 1)).toBe('1 MB');
    expect(formatFileSize(3.5 * 1024 * 1024)).toBe('3.5 MB');
    expect(formatFileSize(2 * 1024 * 1024 * 1024)).toBe('2 GB');
    expect(formatFileSize(2 * 1024 * 1024 * 1024 + 1)).toBe('2 GB');
  });

  it('trims trailing zeros to 1-2 decimals', () => {
    expect(formatFileSize(1024 * 1024 * 1.25)).toBe('1.25 MB');
    expect(formatFileSize(1024 * 1.5)).toBe('1.5 KB');
  });

  it('falls back for invalid input', () => {
    expect(formatFileSize(null)).toBe('—');
    expect(formatFileSize(undefined)).toBe('—');
    expect(formatFileSize('abc')).toBe('—');
    expect(formatFileSize(-1)).toBe('—');
  });
});
