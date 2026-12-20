import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { NameTags } from './NameTags';

/** Elements of the visible tags (measure mirror excluded). */
function visibleTags(container: HTMLElement) {
  return Array.from(
    container.querySelectorAll('.list-tag-cell > .ant-tag'),
  ) as HTMLElement[];
}

/** Texts of the visible tags. */
function visibleTagTexts(container: HTMLElement) {
  return visibleTags(container).map((tag) => tag.textContent);
}

describe('NameTags parsing', () => {
  afterEach(cleanup);

  it('renders one tag per array item', () => {
    const { container } = render(<NameTags value={['运维组', '研发组']} />);

    expect(visibleTagTexts(container)).toEqual(['运维组', '研发组']);
  });

  it('splits a comma-separated string and trims blanks', () => {
    const { container } = render(<NameTags value="a, b ,c" />);

    expect(visibleTagTexts(container)).toEqual(['a', 'b', 'c']);
  });

  it('filters out nullish and empty entries from arrays', () => {
    const { container } = render(<NameTags value={['x', null, '', 'y']} />);

    expect(visibleTagTexts(container)).toEqual(['x', 'y']);
  });

  it('renders an em dash for empty, undefined and null values', () => {
    const { container } = render(
      <>
        <NameTags value="" />
        <NameTags value={undefined} />
        <NameTags value={null} />
        <NameTags value={[]} />
      </>,
    );

    // No tag cell is rendered at all — just the four placeholders.
    expect(container.querySelectorAll('.list-tag-cell')).toHaveLength(0);
    expect(container.textContent.split('—').length - 1).toBe(4);
  });

  it('gives the same name the same deterministic tag color', () => {
    const { container } = render(
      <>
        <NameTags value="ops" />
        <NameTags value={['ops', 'dev']} />
      </>,
    );

    // Only the visible tags — the hidden measure mirror renders copies too.
    const tags = visibleTags(container).filter((tag) => tag.textContent === 'ops');
    expect(tags).toHaveLength(2);
    expect(tags[0].className).toBe(tags[1].className);
  });
});

describe('NameTags overflow', () => {
  let clientWidth = 30;

  beforeEach(() => {
    clientWidth = 30;
    // jsdom has no layout: every cell reports a narrow width and every tag a
    // fixed 20px (+N candidates 8px) so the overflow math can be driven.
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
      configurable: true,
      get() { return clientWidth; },
    });
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
      const width = (this.textContent ?? '').startsWith('+') ? 8 : 20;
      return { width, x: 0, y: 0, top: 0, left: 0, right: width, bottom: 0, height: 10 } as DOMRect;
    });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientWidth;
  });

  it('shows one tag plus a +N overflow tag when the cell is too narrow', () => {
    const { container } = render(<NameTags value={['a', 'b', 'c']} />);

    // Stubbed geometry: 20+20+20 > 30; tag0+overflow(+1) = 28 <= 30 → 1 visible.
    expect(visibleTagTexts(container)).toEqual(['a', '+2']);
  });

  it('lists the hidden names in the overflow tooltip on hover', async () => {
    const { container } = render(<NameTags value={['a', 'b', 'c']} />);

    const overflowTag = visibleTags(container).find(
      (tag) => tag.textContent === '+2',
    );
    expect(overflowTag).toBeTruthy();
    fireEvent.mouseEnter(overflowTag as HTMLElement);

    // antd shows the tooltip after its enter delay; wait for the portal.
    await vi.waitFor(() => {
      // The tooltip renders outside the cell with the hidden names' tags.
      const tooltip = document.querySelector('.list-tag-tooltip');
      expect(tooltip?.textContent).toContain('b');
      expect(tooltip?.textContent).toContain('c');
    });
  });

  it('shows every tag when the cell is wide enough', () => {
    clientWidth = 200;
    const { container } = render(<NameTags value={['a', 'b', 'c']} />);

    expect(visibleTagTexts(container)).toEqual(['a', 'b', 'c']);
  });
});
