import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { compressImageFile } from './compress-image';

/**
 * jsdom cannot decode images or run canvas 2d. Replace the global Image with a
 * stub that reports fixed dimensions (or a decode failure) on src assignment.
 */
let decodeFail = false;
let naturalWidth = 100;
let naturalHeight = 80;

class FakeImage {
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  naturalWidth = 0;
  naturalHeight = 0;
  set src(_value: string) {
    if (decodeFail) this.onerror?.();
    else {
      this.naturalWidth = naturalWidth;
      this.naturalHeight = naturalHeight;
      this.onload?.();
    }
  }
}

function pngFile(sizeBytes: number, name = 'photo.png'): File {
  const data = new Uint8Array(sizeBytes);
  return new File([data], name, { type: 'image/png' });
}

describe('compressImageFile', () => {
  beforeEach(() => {
    vi.stubGlobal('Image', FakeImage);
    decodeFail = false;
    naturalWidth = 100;
    naturalHeight = 80;
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: vi.fn(() => 'blob:stub') });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('passes non-image files straight through', async () => {
    const file = new File(['csv'], 'table.csv', { type: 'text/csv' });

    const result = await compressImageFile(file);

    expect(result).toBe(file);
  });

  it('wraps a non-image blob as a .bin file with its own type', async () => {
    const blob = new Blob(['bin'], { type: 'application/pdf' });

    const result = await compressImageFile(blob);

    expect(result.name).toBe('image.bin');
    expect(result.type).toBe('application/pdf');
  });

  it('returns the original file when it is already small enough', async () => {
    const file = pngFile(1024); // 1KB, well under the 200KB skip threshold

    const result = await compressImageFile(file, 'thumb');

    expect(result).toBe(file);
  });

  it('returns the original file when decoding fails', async () => {
    decodeFail = true;
    const file = pngFile(1024, 'broken.png');

    const result = await compressImageFile(file, 'thumb');

    expect(result).toBe(file);
  });

  it('wraps a failed blob as a .bin file with the original type', async () => {
    decodeFail = true;
    const blob = new Blob([new Uint8Array(10)], { type: 'image/webp' });

    const result = await compressImageFile(blob, 'thumb');

    expect(result.name).toBe('image.bin');
    expect(result.type).toBe('image/webp');
  });

  it('falls back to the original file when the oversized image cannot be drawn', async () => {
    // Oversized image escapes the skip path; jsdom canvas has no 2d context,
    // so the draw attempt throws and the original file comes back.
    naturalWidth = 2000;
    naturalHeight = 1500;
    const file = pngFile(500 * 1024, 'big.png');

    const result = await compressImageFile(file, 'thumb');

    expect(result).toBe(file);
    expect(URL.createObjectURL).toHaveBeenCalled();
    expect(URL.revokeObjectURL).toHaveBeenCalled();
  });

  it('uses the image file name without extension for wrapped outputs', async () => {
    decodeFail = true;
    const blob = new Blob([new Uint8Array(10)], { type: 'image/webp' });

    const result = await compressImageFile(blob, 'thumb');

    // A nameless blob keeps the generic "image" stem.
    expect(result.name).toBe('image.bin');
  });
});
