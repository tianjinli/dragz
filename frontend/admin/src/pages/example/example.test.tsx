import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { ExamplePage } from './index';

vi.mock('@/api/request', () => ({ apiGet: vi.fn() }));

/**
 * The only `<Trans>` in the app, and the only place where react-i18next's
 * interpolation rules are observable: the translation is
 * `这是 <tag>{{plugin}}</tag> 的页面…`, so the value has to land *inside* the
 * component mapped to `tag`. react-i18next 17 changed exactly this path — it now
 * escapes the value for its internal `t()` call and decodes entities after
 * parsing (17.1.10) — so a regression here would silently render the markup as
 * text or drop the interpolation.
 */
afterEach(async () => {
  await i18n.changeLanguage('zh-CN');
});

describe('example plugin page', () => {
  it('interpolates the value inside the mapped component', () => {
    const { container } = render(<ExamplePage />);
    const value = screen.getByText('plugins/example');
    // A real antd Tag, not literal `<tag>` text.
    expect(value.closest('.ant-tag')).not.toBeNull();
    expect(container.textContent).not.toContain('<tag>');
    expect(container.textContent).not.toContain('{{plugin}}');
  });

  it('re-renders the translated copy after a language switch', async () => {
    const { container } = render(<ExamplePage />);
    expect(container.textContent).toContain('的页面');

    await i18n.changeLanguage('en-US');
    expect(container.textContent).toContain('This page belongs to');
    expect(container.textContent).toContain('plugins/example');
  });
});
