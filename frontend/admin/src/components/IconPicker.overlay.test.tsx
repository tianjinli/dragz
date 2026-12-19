import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { IconPicker } from './IconPicker';

vi.mock('@/router/menu-utils', () => {
  const StubIcon = (props: { size?: number }) => (
    <svg aria-hidden data-testid="stub-icon" height={props.size ?? 18} width={props.size ?? 18} />
  );
  return {
    getLucideIconList: () => ([
      { Component: StubIcon, search: 'shield-check', value: 'lucide:shield-check' },
      { Component: StubIcon, search: 'users', value: 'lucide:users' },
    ]),
    iconNode: () => <svg aria-hidden data-testid="selected-icon" />,
  };
});

afterEach(cleanup);

describe('IconPicker', () => {
  it('renders an empty trigger without placeholder text or icon glyph', () => {
    render(<IconPicker id="icon" onChange={vi.fn()} />);
    const picker = document.getElementById('icon')?.closest('.icon-picker');
    expect(picker?.querySelector('.icon-picker-placeholder')).toBeNull();
    expect(picker?.querySelector('.icon-picker-grid-button')).toBeNull();
    expect(picker?.querySelector('svg')).toBeNull();
    expect(picker?.textContent?.trim()).toBe('');
  });

  it('opens icon picker items on click', async () => {
    const onChange = vi.fn();
    render(<IconPicker id="icon" onChange={onChange} />);
    const trigger = screen.getByRole('button', { name: '选择图标' });
    fireEvent.click(trigger);
    await waitFor(() => {
      expect(trigger).toHaveAttribute('aria-expanded', 'true');
      expect(document.querySelector('.icon-picker-item')).not.toBeNull();
    });
    fireEvent.click(document.querySelector('.icon-picker-item')!);
    await waitFor(() => expect(onChange).toHaveBeenCalledWith('lucide:shield-check'));
  });
});
