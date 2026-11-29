/** Human-friendly device / browser labels from a User-Agent string. */

const BROWSERS: Array<{ name: string; patterns: RegExp[] }> = [
  { name: 'Edge', patterns: [/Edg(?:e|A|iOS)?\/(\d+)/i] },
  { name: 'Opera', patterns: [/OPR\/(\d+)/i, /Opera\/(\d+)/i] },
  { name: 'Firefox', patterns: [/Firefox\/(\d+)/i] },
  { name: 'Chrome', patterns: [/CriOS\/(\d+)/i, /Chrome\/(\d+)/i] },
  { name: 'Safari', patterns: [/Version\/(\d+).*Safari/i] },
  { name: 'IE', patterns: [/MSIE (\d+)/i, /Trident\/.*rv:(\d+)/i] },
];

/**
 * Short browser label such as `Edge 157` or `Chrome 157`.
 * Empty input or an unrecognized UA returns an empty string.
 */
export function formatBrowser(userAgent: string | null | undefined): string {
  const ua = (userAgent ?? '').trim();
  if (!ua) return '';
  for (const browser of BROWSERS) {
    for (const pattern of browser.patterns) {
      const match = ua.match(pattern);
      if (match?.[1]) return `${browser.name} ${match[1]}`;
    }
  }
  return '';
}

/**
 * Human device label such as `Pixel 10`, `iPhone`, `iPad`, or `PC`.
 * Prefers an explicit model token in the UA; falls back to OS family.
 */
export function formatDevice(
  userAgent: string | null | undefined,
  deviceName?: string | null,
): string {
  const ua = (userAgent ?? '').trim() || (deviceName ?? '').trim();
  if (!ua) return '';

  const pixel = ua.match(/\bPixel(?:\s+|_)(\d+[a-zA-Z]?)\b/i);
  if (pixel?.[1]) return `Pixel ${pixel[1]}`;

  if (/\biPhone\b/i.test(ua)) return 'iPhone';
  if (/\biPad\b/i.test(ua)) return 'iPad';
  if (/\biPod\b/i.test(ua)) return 'iPod';

  const androidModel = ua.match(/;\s*([^;)]*?)\s+Build\//i);
  if (androidModel?.[1]) {
    const model = androidModel[1].replace(/_/g, ' ').trim();
    if (model && !/^Android\b/i.test(model) && model.toLowerCase() !== 'wv') {
      return model;
    }
  }

  if (/\bAndroid\b/i.test(ua)) return 'Android';
  if (/\bMacintosh\b|\bMac OS X\b/i.test(ua)) return 'Mac';
  if (/\bWindows\b|\bWin64\b|\bWin32\b/i.test(ua)) return 'PC';
  if (/\bLinux\b/i.test(ua) && !/\bAndroid\b/i.test(ua)) return 'Linux';
  if (/\bCrOS\b/i.test(ua)) return 'Chromebook';

  return '';
}
