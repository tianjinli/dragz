import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { ContentPreview, LayoutPreview } from './LayoutPreviews';

const LAYOUT_TYPES = [
  'sidebar-nav',
  'sidebar-mixed-nav',
  'header-nav',
  'header-sidebar-nav',
  'mixed-nav',
  'header-mixed-nav',
] as const;

describe('LayoutPreview', () => {
  afterEach(cleanup);

  it('renders a distinct svg frame for every layout type', () => {
    const { container } = render(
      <>
        {LAYOUT_TYPES.map((type) => (
          <LayoutPreview key={type} type={type} />
        ))}
      </>,
    );

    const svgs = container.querySelectorAll('svg');
    expect(svgs).toHaveLength(LAYOUT_TYPES.length);
    const signatures = new Set(Array.from(svgs).map((svg) => svg.innerHTML));
    // Every layout gets its own drawing.
    expect(signatures.size).toBe(LAYOUT_TYPES.length);
    expect(container.querySelectorAll('svg[aria-hidden="true"]')).toHaveLength(LAYOUT_TYPES.length);
  });

  it('draws the blue sider for sidebar layouts and not for header-nav', () => {
    const sidebar = render(<LayoutPreview type="sidebar-nav" />);
    const sider = sidebar.container.querySelector('rect[fill="var(--primary)"]');
    expect(sider?.getAttribute('width')).toBe('23');

    cleanup();
    const header = render(<LayoutPreview type="header-nav" />);
    // The header fills the full width instead of a vertical sider.
    expect(header.container.querySelector('rect[fill="var(--primary)"]')?.getAttribute('width')).toBe('96');
  });

  it('returns nothing for unknown layout types', () => {
    const { container } = render(<LayoutPreview type={'unknown' as never} />);

    expect(container.querySelector('svg')).toBeNull();
  });
});

describe('ContentPreview', () => {
  afterEach(cleanup);

  it('draws the full-width content for wide mode', () => {
    const { container } = render(<ContentPreview type="wide" />);

    const blocks = container.querySelectorAll('rect[opacity=".04"]');
    expect(blocks).toHaveLength(1);
    expect(blocks[0].getAttribute('width')).toBe('96');
    // No compact-mode squeeze rails.
    expect(container.querySelector('path')).toBeNull();
  });

  it('draws the squeezed content and rails for compact mode', () => {
    const { container } = render(<ContentPreview type="compact" />);

    const block = container.querySelector('rect[opacity=".04"]');
    expect(block?.getAttribute('width')).toBe('64');
    expect(container.querySelector('path')).not.toBeNull();
  });
});
