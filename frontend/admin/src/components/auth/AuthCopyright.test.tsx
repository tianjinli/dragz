import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { useLocaleStore } from '@/stores/locale';
import { AuthCopyright } from './AuthCopyright';

describe('AuthCopyright', () => {
  afterEach(() => {
    cleanup();
    useLocaleStore.setState({ locale: 'zh-CN' });
  });

  it('shows the ICP link for zh-CN with a fallback beian href', () => {
    render(<AuthCopyright companyName="" companySiteLink="" copyright="" icp="京ICP备0001号" icpLink="" />);

    const icp = document.querySelector('.auth-copyright a') as HTMLAnchorElement;
    expect(icp.textContent).toBe('京ICP备0001号');
    expect(icp.getAttribute('href')).toBe('https://beian.miit.gov.cn/');
    expect(icp.getAttribute('target')).toBe('_blank');
    expect(icp.getAttribute('rel')).toBe('noopener noreferrer');
  });

  it('uses the configured icpLink when present', () => {
    render(<AuthCopyright companyName="" companySiteLink="" copyright="" icp="京ICP备0001号" icpLink="https://icp.example.cn" />);

    expect(document.querySelector('.auth-copyright a')?.getAttribute('href')).toBe('https://icp.example.cn');
  });

  it('hides the ICP link for non zh-CN locales', () => {
    useLocaleStore.setState({ locale: 'en-US' });
    render(<AuthCopyright companyName="Dragz" companySiteLink="" copyright="© Dragz" icp="京ICP备0001号" icpLink="" />);

    expect(document.querySelector('.auth-copyright a')).toBeNull();
    expect(document.querySelector('.auth-copyright')?.textContent).toContain('© Dragz');
  });

  it('falls back to the current year when the copyright text is blank', () => {
    render(<AuthCopyright companyName="" companySiteLink="" copyright="" icp="" icpLink="" />);

    expect(document.querySelector('.auth-copyright')?.textContent).toContain(
      `Copyright © ${new Date().getFullYear()}`,
    );
  });

  it('links the company name to the site when both are given', () => {
    render(<AuthCopyright companyName="Dragz" companySiteLink="https://dragz.io" copyright="© Dragz" icp="" icpLink="" />);

    const links = document.querySelectorAll('.auth-copyright a');
    expect(links).toHaveLength(1);
    expect(links[0].textContent).toBe('Dragz');
    expect(links[0].getAttribute('href')).toBe('https://dragz.io');
  });

  it('renders the company as plain text without a site link', () => {
    render(<AuthCopyright companyName="Dragz" companySiteLink="  " copyright="© Dragz" icp="" icpLink="" />);

    expect(document.querySelector('.auth-copyright a')).toBeNull();
    expect(document.querySelector('.auth-copyright')?.textContent).toContain('Dragz');
  });

  it('omits the company block when the name is blank', () => {
    render(<AuthCopyright companyName="" companySiteLink="https://dragz.io" copyright="© Dragz" icp="" icpLink="" />);

    expect(document.querySelector('.auth-copyright')?.textContent).toBe('© Dragz');
  });
});
