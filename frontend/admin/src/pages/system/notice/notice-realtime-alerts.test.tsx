import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { useMessagesStore, type InboxItem } from './messages';
import { NoticeRealtimeAlerts } from './notice-realtime-alerts';

vi.mock('./api', () => ({
  getMyNoticeApi: vi.fn(async (id: number) => ({
    id,
    title: '短公告',
    content: '<p>短正文</p>',
  })),
}));

function LocationProbe() {
  const location = useLocation();
  return <span data-testid="location">{`${location.pathname}${location.search}`}</span>;
}

describe('NoticeRealtimeAlerts marquee', () => {
  const marqueeItem: InboxItem = {
    id: 20,
    kind: 'notice',
    title: '短公告',
    content: '<p>短正文</p>',
    noticeType: 'announcement',
    priority: 'urgent',
    read: false,
    at: '2026-11-28T13:00:00Z',
    raw: { id: 20, title: '短公告', content: '<p>短正文</p>' },
  };

  const markRead = vi.fn(async (_item: InboxItem) => undefined);
  const originalMarkRead = useMessagesStore.getState().markRead;

  beforeEach(async () => {
    await i18n.changeLanguage('zh-CN');
    markRead.mockClear();
    useMessagesStore.setState({
      items: [marqueeItem],
      marqueeItems: [marqueeItem],
      markRead,
    });
  });

  afterEach(() => {
    cleanup();
    useMessagesStore.setState({
      items: [],
      marqueeItems: [],
      markRead: originalMarkRead,
    });
  });

  it('always scrolls and opens the detail drawer without navigating', async () => {
    render(
      <MemoryRouter initialEntries={['/users']}>
        <NoticeRealtimeAlerts />
        <LocationProbe />
      </MemoryRouter>,
    );

    const marqueeButton = screen.getByRole('button', { name: /短公告/ });
    expect(marqueeButton.querySelector('.notice-marquee-body.is-scrolling-once')).not.toBeNull();
    // One message, one node: the same notice never shows twice at once.
    expect(within(marqueeButton).getAllByText('短正文')).toHaveLength(1);

    fireEvent.click(marqueeButton);

    expect(markRead).toHaveBeenCalledWith(marqueeItem);
    expect(screen.getByTestId('location')).toHaveTextContent('/users');
    useMessagesStore.setState({ items: [], marqueeItems: [] });

    const drawer = (await screen.findByText('公告详情')).closest('[role="dialog"]') as HTMLElement;
    expect(drawer).not.toBeNull();
    expect(within(drawer).getByText('短公告')).toBeInTheDocument();
    expect(within(drawer).getByText('短正文')).toBeInTheDocument();
  }, 120000);

  it('shows one notice at a time and advances to the next after a full pass', async () => {
    const second: InboxItem = {
      ...marqueeItem,
      id: 21,
      title: '第二条',
      content: '<p>第二正文</p>',
    };
    useMessagesStore.setState({
      items: [marqueeItem, second],
      marqueeItems: [marqueeItem, second],
      markRead,
    });

    render(
      <MemoryRouter initialEntries={['/users']}>
        <NoticeRealtimeAlerts />
      </MemoryRouter>,
    );

    // Only the head of the queue is on screen; the next one waits its turn.
    const first = screen.getByRole('button', { name: /短公告/ });
    expect(screen.queryByText('第二条')).toBeNull();

    fireEvent.animationEnd(first.querySelector('.notice-marquee-body')!);

    expect(await screen.findByRole('button', { name: /第二条/ })).toBeInTheDocument();
    expect(screen.queryByText('短公告')).toBeNull();
  }, 120000);
});
