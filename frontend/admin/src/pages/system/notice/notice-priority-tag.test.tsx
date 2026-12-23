import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { NoticePriorityTag } from './notice-priority-tag';

describe('NoticePriorityTag', () => {
  afterEach(cleanup);
  it('renders the urgent priority with the error style', () => {
    render(<NoticePriorityTag priority="urgent" />);

    const tag = document.querySelector('.notice-priority-tag') as HTMLElement;
    expect(tag.className).toContain('is-urgent');
    expect(tag.textContent).toBe('紧急');
  });

  it('renders important as warning and normal as default', () => {
    render(
      <>
        <NoticePriorityTag priority="important" />
        <NoticePriorityTag priority="normal" />
      </>,
    );

    const tags = document.querySelectorAll('.notice-priority-tag');
    expect(tags[0].className).toContain('is-important');
    expect(tags[0].textContent).toBe('重要');
    expect(tags[1].className).toContain('is-normal');
    expect(tags[1].textContent).toBe('普通');
  });

  it('normalizes unknown values to normal', () => {
    render(<NoticePriorityTag priority="high" />);

    expect(document.querySelector('.notice-priority-tag')?.className).toContain('is-normal');
  });

  it('defaults to normal when the priority is missing', () => {
    render(<NoticePriorityTag />);

    expect(document.querySelector('.notice-priority-tag')?.className).toContain('is-normal');
  });
});
