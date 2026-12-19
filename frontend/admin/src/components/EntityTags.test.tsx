import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { EntityTags } from './EntityTags';

afterEach(cleanup);

/** Tags actually shown (the measuring mirror is aria-hidden). */
function visibleTags(container: HTMLElement): string[] {
  return Array.from(
    container.querySelectorAll('.list-tag-cell > .ant-tag'),
  ).map((node) => node.textContent ?? '');
}

describe('EntityTags', () => {
  it('renders plain references as filled tags without a state suffix', () => {
    const { container } = render(
      <EntityTags items={[{ name: '管理员' }, { name: '审计员' }]} />,
    );
    expect(visibleTags(container)).toEqual(['管理员', '审计员']);
    expect(container.querySelector('.ant-tag.tag-inactive')).toBeNull();
  });

  it('suffixes only the disabled entries and orders them last', () => {
    const { container } = render(
      <EntityTags
        items={[
          { id: 1, name: '技术组长', enabled: false },
          { id: 2, name: '管理员' },
          { id: 3, name: '前端工程师', enabled: true },
        ]}
      />,
    );
    expect(visibleTags(container)).toEqual([
      '管理员',
      '前端工程师',
      '技术组长 · 已停用',
    ]);
  });

  it('drops blank names and falls back to the empty dash', () => {
    const blank = render(<EntityTags items={[{ name: '  ' }]} />);
    expect(blank.container.textContent).toBe('—');
    blank.unmount();
    const empty = render(<EntityTags />);
    expect(empty.container.textContent).toBe('—');
  });

  it('expand shows every tag wrapped, with no mirror or overflow tag', () => {
    const { container } = render(
      <EntityTags
        expand
        items={[{ name: '管理员' }, { name: '审计员' }, { name: '运营' }]}
      />,
    );
    expect(visibleTags(container)).toEqual(['管理员', '审计员', '运营']);
    expect(container.querySelector('.list-tag-cell-expand')).not.toBeNull();
    expect(container.querySelector('.list-tag-measure')).toBeNull();
    expect(container.querySelector('.list-tag-overflow')).toBeNull();
  });
});
