import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SwitchSettingRow } from './SwitchSettingRow';

describe('SwitchSettingRow', () => {
  afterEach(cleanup);

  it('shows the off summary and badge when unchecked', () => {
    render(
      <StrictMode>
        <SwitchSettingRow
          checked={false}
          descriptionOff="Visible in sidebar navigation"
          descriptionOn="Hidden from sidebar"
          title="Hide menu"
        />
      </StrictMode>,
    );

    expect(screen.getByText('Hide menu')).toBeInTheDocument();
    expect(screen.getByText('Visible in sidebar navigation')).toBeInTheDocument();
    expect(screen.getByText('停用', { selector: '.switch-setting-badge' })).toBeInTheDocument();
    expect(screen.getByRole('switch')).toHaveAttribute('aria-checked', 'false');
  });

  it('does not show a field hint control when hint is omitted', () => {
    render(
      <SwitchSettingRow
        checked
        descriptionOff="Off"
        descriptionOn="On summary"
        title="Tenant admin"
      />,
    );

    expect(screen.queryByRole('button', { name: '字段说明' })).not.toBeInTheDocument();
    expect(screen.getByText('On summary')).toBeInTheDocument();
  });

  it('calls onChange when the switch is toggled', () => {
    const onChange = vi.fn();
    render(
      <SwitchSettingRow
        checked={false}
        descriptionOff="Off"
        descriptionOn="On"
        title="Tenant admin"
        onChange={onChange}
      />,
    );

    fireEvent.click(screen.getByRole('switch'));
    expect(onChange).toHaveBeenCalledWith(true, expect.anything());
  });
});