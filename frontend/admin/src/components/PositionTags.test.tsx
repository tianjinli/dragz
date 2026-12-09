import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { PositionTags, positionLabel } from './PositionTags';

afterEach(cleanup);

describe('PositionTags', () => {
  it('marks a disabled position instead of dropping the assignment', () => {
    render(
      <PositionTags
        items={[
          { id: 1, name: '前端工程师', enabled: true },
          { id: 2, name: '技术组长', enabled: false },
        ]}
      />,
    );
    expect(screen.getByText('前端工程师')).toBeTruthy();
    expect(screen.getAllByText(/技术组长/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/已停用/).length).toBeGreaterThan(0);
  });

  it('renders the empty-cell dash when nothing is assigned', () => {
    render(<PositionTags />);
    expect(screen.getByText('—')).toBeTruthy();
  });

  it('labels text contexts the same way', () => {
    expect(positionLabel({ name: '技术组长', enabled: false }, '已停用')).toBe(
      '技术组长 · 已停用',
    );
    expect(positionLabel({ name: '技术组长', enabled: true }, '已停用')).toBe(
      '技术组长',
    );
  });
});
