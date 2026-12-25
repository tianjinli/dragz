import { fireEvent, render, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { UserSocialBinding } from '@/api/system';

// jsdom has no layout geometry, so useTagOverflow never overflows on its own;
// fix the visible count to 1 so the +N overflow tooltip is exercised.
vi.mock('@/hooks/useTagOverflow', () => ({
  useTagOverflow: () => ({
    visibleCount: 1,
    containerRef: { current: null },
    measureRef: { current: null },
  }),
}));

import { SocialBindingsCell } from './SocialBindingCards';

const bindings: UserSocialBinding[] = [
  {
    id: 3,
    providerType: 'github',
    providerName: 'GitHub 生产',
    externalUserId: '1001',
    externalUsername: 'alice-gh',
    externalEmail: 'alice@example.com',
    boundAt: '2026-12-01T10:20:30+08:00',
    lastLoginAt: null,
  },
  {
    id: 4,
    providerType: 'wechat',
    providerName: '微信登录',
    externalUserId: 'wx-1002',
    externalUsername: 'alice-wx',
    externalEmail: '',
    boundAt: '2026-12-02T10:20:30+08:00',
    lastLoginAt: null,
  },
];

describe('SocialBindingsCell', () => {
  it('lists only hidden providers as standard labels in the +N tooltip, without detail navigation', async () => {
    const onShowDetail = vi.fn();
    render(
      <SocialBindingsCell bindings={bindings} onShowDetail={onShowDetail} />,
    );

    const visibleTags = Array.from(
      document.querySelectorAll('.list-tag-cell > .ant-tag'),
    ).map((n) => n.textContent);
    expect(visibleTags).toEqual(['GitHub', '+1']);

    const overflow = document.querySelector(
      '.list-tag-overflow',
    ) as HTMLElement;
    fireEvent.mouseEnter(overflow);

    await waitFor(() => {
      const tip = document.querySelector(
        '.ant-tooltip .list-tag-tooltip',
      ) as HTMLElement;
      expect(tip).toBeInTheDocument();
      expect(
        Array.from(tip.querySelectorAll('.ant-tag')).map((n) => n.textContent),
      ).toEqual(['微信扫码']);
    });

    // The +N tag and its tooltip entries are display-only; only visible tags
    // link to the detail drawer.
    fireEvent.click(overflow);
    Array.from(
      document.querySelectorAll('.ant-tooltip .list-tag-tooltip .ant-tag'),
    ).forEach((tag) => fireEvent.click(tag));
    expect(onShowDetail).not.toHaveBeenCalled();

    fireEvent.click(
      document.querySelector('.list-tag-cell > .ant-tag') as HTMLElement,
    );
    expect(onShowDetail).toHaveBeenCalledTimes(1);
  });
});
