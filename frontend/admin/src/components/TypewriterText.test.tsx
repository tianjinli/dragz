import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { TypewriterText } from './auth/TypewriterText';

describe('TypewriterText', () => {
  afterEach(cleanup);

  it('keeps the full text in the DOM for readers and tests', () => {
    const { getByText } = render(<TypewriterText text="Dragz Admin" />);

    expect(getByText('Dragz Admin')).toBeTruthy();
  });

  it('generates keyframes scaled to the character count', () => {
    render(<TypewriterText text="abc" />);

    const style = document.querySelector('style') as HTMLStyleElement;
    // 3 chars * 55ms typing + 2500ms pause = 2665ms total.
    expect(style.textContent).toContain('@keyframes auth-tw-3-165-text');
    expect(style.textContent).toContain('@keyframes auth-tw-3-165-caret');
    expect(style.textContent).toContain('steps(3, end)');
    expect(style.textContent).toContain('clip-path: inset(0 100% 0 0)');

    const text = document.querySelector('.auth-typewriter-text') as HTMLElement;
    expect(text.style.animation).toContain('auth-tw-3-165-text 2665ms linear infinite');

    const caret = document.querySelector('.auth-typewriter-caret') as HTMLElement;
    expect(caret.getAttribute('aria-hidden')).toBe('true');
    expect(caret.style.animation).toContain('auth-tw-3-165-caret 2665ms linear infinite');
  });

  it('caps the typing duration for long text', () => {
    render(<TypewriterText text={'a'.repeat(100)} />);

    const style = document.querySelector('style') as HTMLStyleElement;
    // 100 chars would be 5500ms; the cap is 2600ms (+2500ms pause = 5100ms).
    expect(style.textContent).toContain('@keyframes auth-tw-100-2600-text');

    const text = document.querySelector('.auth-typewriter-text') as HTMLElement;
    expect(text.style.animation).toContain('auth-tw-100-2600-text 5100ms linear infinite');
  });

  it('counts CJK text per code point', () => {
    render(<TypewriterText text="你好" />);

    const style = document.querySelector('style') as HTMLStyleElement;
    expect(style.textContent).toContain('@keyframes auth-tw-2-110-text');
  });

  it('blinks the caret during the pause phase', () => {
    render(<TypewriterText text="ab" />);

    const style = document.querySelector('style') as HTMLStyleElement;
    // typing 110ms + pause 2500ms; caret frames toggle opacity every 500ms
    // after the typing phase (610/2610 ≈ 23.37%, 1110/2610 ≈ 42.53%).
    expect(style.textContent).toMatch(/23\.\d{2}% \{ left: 100%; opacity: 0/);
    expect(style.textContent).toMatch(/42\.\d{2}% \{ left: 100%; opacity: 1/);
  });
});
