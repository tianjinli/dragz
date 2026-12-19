import { describe, expect, it } from 'vitest';
import { formatBrowser, formatDevice } from './user-agent';

describe('formatBrowser', () => {
  it('returns name plus major version for common browsers', () => {
    expect(
      formatBrowser(
        'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36 Edg/157.0.0.0',
      ),
    ).toBe('Edge 157');
    expect(
      formatBrowser(
        'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.7339.81 Safari/537.36',
      ),
    ).toBe('Chrome 157');
    expect(
      formatBrowser(
        'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15',
      ),
    ).toBe('Safari 17');
  });

  it('returns empty for blank input', () => {
    expect(formatBrowser('')).toBe('');
    expect(formatBrowser(undefined)).toBe('');
  });
});

describe('formatDevice', () => {
  it('parses phones and desktops', () => {
    expect(
      formatDevice(
        'Mozilla/5.0 (Linux; Android 15; Pixel 10) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Mobile Safari/537.36',
      ),
    ).toBe('Pixel 10');
    expect(
      formatDevice(
        'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1',
      ),
    ).toBe('iPhone');
    expect(
      formatDevice(
        'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36',
      ),
    ).toBe('PC');
  });

  it('falls back to deviceName when UA is empty', () => {
    expect(formatDevice('', 'Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X)')).toBe('iPad');
  });
});
