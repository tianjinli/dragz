import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getMailStatusApi: vi.fn(),
  navigate: vi.fn(),
  hasAccessByCodes: vi.fn(),
  location: {
    pathname: '/system/members/index',
    search: '',
    state: null as unknown,
    key: 'default',
  },
}));

vi.mock('@/api/system', () => ({
  getMailStatusApi: mocks.getMailStatusApi,
}));

vi.mock('@/stores/access', () => ({
  hasAccessByCodes: mocks.hasAccessByCodes,
}));

vi.mock('react-router-dom', () => ({
  useNavigate: () => mocks.navigate,
  useLocation: () => mocks.location,
}));

import { MAIL_CONFIG_URL, MAIL_GUARD_RESUME_KEY, useMailGuard } from './useMailGuard';

function Probe({ onResume }: { onResume?: () => void }) {
  const [ran, setRan] = useState(false);
  const { request, modal } = useMailGuard({ action: 'invite', onResume });
  return (
    <>
      <button type="button" onClick={() => request(() => setRan(true))}>
        guarded
      </button>
      {ran ? <p>action ran</p> : null}
      {modal}
    </>
  );
}

describe('useMailGuard', () => {
  beforeEach(() => {
    sessionStorage.clear();
    mocks.navigate.mockReset();
    mocks.getMailStatusApi.mockReset();
    mocks.hasAccessByCodes.mockReset().mockReturnValue(true);
    mocks.location.state = null;
    mocks.location.key = 'default';
  });
  afterEach(cleanup);

  it('runs the action directly when mail is configured', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: true });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('action ran')).toBeInTheDocument();
    expect(screen.queryByText('邮件服务暂不可用')).toBeNull();
  });

  it('opens the guide and records a resume when mail is unconfigured', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: false });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('邮件服务暂不可用')).toBeInTheDocument();
    expect(JSON.parse(sessionStorage.getItem(MAIL_GUARD_RESUME_KEY)!)).toEqual({
      from: '/system/members/index',
      action: 'invite',
    });
  });

  it('deep-links to mail config with create for users who can configure', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: false });
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    fireEvent.click(await screen.findByRole('button', { name: '去配置邮件' }));
    expect(mocks.navigate).toHaveBeenCalledWith(MAIL_CONFIG_URL);
    // Menu route path, not component path, and no `create` flag: the operator
    // picks how to make mail usable; any write re-probes and resumes.
    expect(MAIL_CONFIG_URL).toBe('/platform/config?tab=mail');
  });

  it('does not navigate for users without configure permission', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: false });
    mocks.hasAccessByCodes.mockReturnValue(false);
    render(<Probe />);

    fireEvent.click(screen.getByRole('button', { name: 'guarded' }));
    expect(await screen.findByText('邮件服务暂不可用')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /确\s*定/ }));
    expect(mocks.navigate).not.toHaveBeenCalled();
  });

  it('resumes the guarded action once after returning from mail config', async () => {
    const onResume = vi.fn();
    mocks.location.state = { mailGuardResume: 'invite' };
    mocks.location.key = 'return-key';
    render(<Probe onResume={onResume} />);

    expect(onResume).toHaveBeenCalledTimes(1);
    expect(mocks.navigate).toHaveBeenCalledWith('/system/members/index', {
      replace: true,
      state: null,
    });
  });

  it('does not resume an unrelated action', () => {
    const onResume = vi.fn();
    mocks.location.state = { mailGuardResume: 'sendTest' };
    render(<Probe onResume={onResume} />);
    expect(onResume).not.toHaveBeenCalled();
  });
});
