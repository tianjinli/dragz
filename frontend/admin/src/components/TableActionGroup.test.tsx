import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TableActionGroup, type TableAction } from './TableActionGroup';

class ResizeObserverMock {
  observe() {}
  unobserve() {}
  disconnect() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverMock);

afterEach(() => cleanup());

describe('TableActionGroup more menu', () => {
  it('closes the overflow menu after clicking a more-menu item', async () => {
    const onHistory = vi.fn();
    const actions: TableAction[] = [
      { icon: <span>e</span>, label: '编辑', onClick: vi.fn() },
      { icon: <span>d</span>, label: '删除', danger: true, onClick: vi.fn() },
      { icon: <span>h</span>, label: '改价历史', inMore: true, onClick: onHistory },
      { icon: <span>s</span>, label: '库存流水', inMore: true, onClick: vi.fn() },
    ];

    render(<TableActionGroup actions={actions} />);

    fireEvent.click(screen.getByRole('button', { name: '更多操作' }));
    expect(await screen.findByRole('button', { name: '改价历史' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '改价历史' }));
    expect(onHistory).toHaveBeenCalledTimes(1);

    await waitFor(() => {
      expect(document.querySelector('.ant-dropdown:not(.ant-dropdown-hidden)')).toBeNull();
      expect(screen.queryByRole('button', { name: '改价历史' })).not.toBeInTheDocument();
    });
  });
});

describe('TableActionGroup destructive confirm', () => {
  it('never quotes the button label as the deleted object name', async () => {
    const actions: TableAction[] = [
      { icon: <span>d</span>, label: '删除', danger: true, onClick: vi.fn() },
    ];

    render(<TableActionGroup actions={actions} />);
    fireEvent.click(screen.getByRole('button', { name: '删除' }));

    expect(await screen.findByText('确定删除吗？')).toBeInTheDocument();
    expect(screen.queryByText('确定删除「删除」吗？')).not.toBeInTheDocument();
  });

  it('names the deleted row when confirmName is provided', async () => {
    const actions: TableAction[] = [
      {
        icon: <span>d</span>,
        label: '删除',
        danger: true,
        confirmName: 'photo.png',
        onClick: vi.fn(),
      },
    ];

    render(<TableActionGroup actions={actions} />);
    fireEvent.click(screen.getByRole('button', { name: '删除' }));

    expect(await screen.findByText('确定删除「photo.png」吗？')).toBeInTheDocument();
  });

  it('uses a custom confirm title for non-delete destructive actions', async () => {
    const actions: TableAction[] = [
      {
        icon: <span>f</span>,
        label: '强制下线',
        danger: true,
        confirmTitle: '确定强制下线「admin」吗？',
        onClick: vi.fn(),
      },
    ];

    render(<TableActionGroup actions={actions} />);
    fireEvent.click(screen.getByRole('button', { name: '强制下线' }));

    expect(await screen.findByText('确定强制下线「admin」吗？')).toBeInTheDocument();
  });

  it('uses a custom description instead of the generic delete detail', async () => {
    const actions: TableAction[] = [
      {
        icon: <span>f</span>,
        label: '强制下线',
        danger: true,
        confirmTitle: '确定强制下线「admin」吗？',
        confirmDescription: '该用户的会话将被撤销，需要重新登录。',
        onClick: vi.fn(),
      },
    ];

    render(<TableActionGroup actions={actions} />);
    fireEvent.click(screen.getByRole('button', { name: '强制下线' }));

    expect(
      await screen.findByText('该用户的会话将被撤销，需要重新登录。'),
    ).toBeInTheDocument();
    expect(screen.queryByText('删除后无法恢复，请确认该记录已不再需要。')).not.toBeInTheDocument();
  });
});
