import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { avatarInitial, UserAvatar, UserAvatarCell } from './UserAvatar';
import { DefaultAvatar } from './DefaultAvatar';

describe('avatarInitial', () => {
  it('uppercases the first latin letter', () => {
    expect(avatarInitial('john')).toBe('J');
    expect(avatarInitial('  john ')).toBe('J');
    expect(avatarInitial('Alice')).toBe('A');
  });

  it('keeps CJK characters as-is', () => {
    expect(avatarInitial('张三')).toBe('张');
  });

  it('keeps non-letter first characters unchanged', () => {
    expect(avatarInitial('1admin')).toBe('1');
    expect(avatarInitial('😀user')).toBe('😀');
  });

  it('returns empty for blank or missing names', () => {
    expect(avatarInitial('')).toBe('');
    expect(avatarInitial('   ')).toBe('');
    expect(avatarInitial(undefined)).toBe('');
  });
});

describe('UserAvatar', () => {
  afterEach(cleanup);
  it('shows the initial when no image is given', () => {
    render(<UserAvatar name="john" size={32} />);

    const initial = document.querySelector('.user-avatar-initial') as HTMLElement;
    expect(initial.textContent).toBe('J');
    expect(initial.style.fontSize).toBe('13px');
    expect(document.querySelector('.user-avatar img')).toBeNull();
  });

  it('shows the image when a src is given', () => {
    render(<UserAvatar name="john" size={32} src="/a.png" />);

    const img = document.querySelector('.user-avatar img') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe('/a.png');
    expect(document.querySelector('.user-avatar-initial')).toBeNull();
  });

  it('falls back to the initial after the image fails to load', () => {
    render(<UserAvatar name="张三" size={32} src="/broken.png" />);

    fireEvent.error(document.querySelector('.user-avatar img') as HTMLImageElement);
    expect(screen.getByText('张')).toBeTruthy();
    expect(document.querySelector('.user-avatar img')).toBeNull();
  });

  it('renders the placeholder icon without a name or image', () => {
    render(<UserAvatar size={32} />);

    expect(document.querySelector('.user-avatar-initial')).toBeNull();
    expect(document.querySelector('.user-avatar img')).toBeNull();
    expect(document.querySelector('.user-avatar svg')).not.toBeNull();
  });
});

describe('UserAvatarCell', () => {
  afterEach(cleanup);
  it('renders a plain cell without onClick', () => {
    render(<UserAvatarCell name="john" src="/a.png" />);

    expect(document.querySelector('button')).toBeNull();
    expect(document.querySelector('.user-avatar')).not.toBeNull();
  });

  it('becomes a labelled preview button with onClick', () => {
    const onClick = vi.fn();
    render(<UserAvatarCell label="预览头像" name="john" onClick={onClick} src="/a.png" />);

    const button = screen.getByLabelText('预览头像');
    fireEvent.click(button);
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});

describe('DefaultAvatar', () => {
  afterEach(cleanup);
  it('shows the initial of the given name', () => {
    render(<DefaultAvatar name="john" />);

    expect(document.querySelector('.default-avatar-initial')?.textContent).toBe('J');
  });

  it('shows the placeholder icon for a blank name', () => {
    render(<DefaultAvatar name="  " />);

    expect(document.querySelector('.default-avatar-initial')).toBeNull();
    expect(document.querySelector('.default-avatar svg')).not.toBeNull();
  });
});
