import type { ReactNode } from 'react';
import { useLocaleStore } from '@/stores/locale';

function ExternalLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} rel="noopener noreferrer" target="_blank">
      {children}
    </a>
  );
}

/** Footer identity. All fields come from the deployment-wide sys_config so a
 * single admin edit updates every user's footer and the login page. */
export interface CopyrightInfo {
  companyName: string;
  companySiteLink: string;
  copyright: string;
  icp: string;
  icpLink: string;
}

export function AuthCopyright({ companyName, companySiteLink, copyright, icp, icpLink }: CopyrightInfo) {
  const locale = useLocaleStore((state) => state.locale);
  const site = (companySiteLink || '').trim();
  const company = (companyName || '').trim();
  const notice = (copyright || '').trim() || `Copyright © ${new Date().getFullYear()}`;
  const showIcp = locale === 'zh-CN' && Boolean((icp || '').trim());
  return (
    <div className="auth-copyright">
      {showIcp ? (
        <ExternalLink href={(icpLink || '').trim() || 'https://beian.miit.gov.cn/'}>{icp}</ExternalLink>
      ) : null}
      <span>{notice}</span>
      {company ? (site ? <ExternalLink href={site}>{company}</ExternalLink> : <span>{company}</span>) : null}
    </div>
  );
}
