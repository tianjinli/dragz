import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { PositionTags } from './PositionTags';

afterEach(cleanup);

/** Tags actually shown in the cell (the measuring mirror is aria-hidden). */
function visibleTags(container: HTMLElement): string[] {
  return Array.from(
    container.querySelectorAll('.list-tag-cell > .ant-tag'),
  ).map((node) => node.textContent ?? '');
}

describe('PositionTags', () => {
  it('marks a disabled position with the `· 已停用` suffix', () => {
    const { container } = render(
      <PositionTags
        items={[
          { id: 1, name: '前端工程师', enabled: true },
          { id: 2, name: '技术组长', enabled: false },
        ]}
      />,
    );
    expect(visibleTags(container)).toEqual(['前端工程师', '技术组长 · 已停用']);
  });

  it('keeps active tags first and sinks disabled ones to the end', () => {
    const { container } = render(
      <PositionTags
        items={[
          { id: 3, name: '已停用岗位', enabled: false },
          { id: 4, name: '在岗岗位', enabled: true },
        ]}
      />,
    );
    expect(visibleTags(container)).toEqual(['在岗岗位', '已停用岗位 · 已停用']);
  });

  it('styles the disabled tag with the neutral colour only', () => {
    const { container } = render(
      <PositionTags items={[{ id: 2, name: '技术组长', enabled: false }]} />,
    );
    const inactive = container.querySelector(
      '.list-tag-cell > .ant-tag.tag-inactive',
    );
    // No icon, no badge, no dashed border — just the same tag in a muted colour.
    expect(inactive?.textContent).toBe('技术组长 · 已停用');
    expect(inactive?.querySelector('.ant-tag, .tag-inactive-mark')).toBeNull();
  });

  it('renders the empty-cell dash when nothing is assigned', () => {
    render(<PositionTags />);
    expect(screen.getByText('—')).toBeTruthy();
  });
});
