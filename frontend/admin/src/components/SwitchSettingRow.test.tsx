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

  it('shows the on summary when checked', () => {
    render(
      <SwitchSettingRow
        checked
        descriptionOff="Off"
        descriptionOn="On summary"
        title="Tenant admin"
      />,
    );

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

  it('renders the help tooltip only on hover of the title icon', async () => {
    render(
      <SwitchSettingRow
        checked={false}
        descriptionOff="Off"
        descriptionOn="On"
        title="Path-style access"
        tooltip="Recommended for MinIO"
      />,
    );

    const tip = screen.getByLabelText('Recommended for MinIO');
    expect(tip.querySelector('svg')).not.toBeNull();
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();

    fireEvent.mouseEnter(tip);
    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      'Recommended for MinIO',
    );
  });
});