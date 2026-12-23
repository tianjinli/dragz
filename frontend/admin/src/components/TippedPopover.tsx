import { Dropdown, Tooltip } from 'antd';
import type { MenuProps } from 'antd';
import { useState } from 'react';
import type { ReactElement } from 'react';

/**
 * Dropdown clones its trigger, so a Tooltip nested inside it keeps showing after
 * the menu opens. The header sits at the very top of the viewport, which leaves
 * no room for the default `top` placement — the tip flips to `bottom`, lands
 * exactly on the menu, and its higher z-index hides the first entries. Suppress
 * the tip while the menu is open; the button keeps its aria-label either way.
 */
export function TippedDropdown({
  title,
  items,
  selectedKeys,
  onSelect,
  placement = 'bottomRight',
  children,
}: {
  title: string;
  items: MenuProps['items'];
  selectedKeys?: string[];
  onSelect: NonNullable<MenuProps['onClick']>;
  placement?: 'bottomLeft' | 'bottomRight';
  children: ReactElement;
}) {
  const [menuOpen, setMenuOpen] = useState(false);
  const [hovered, setHovered] = useState(false);
  return (
    <Dropdown
      menu={{ items, selectedKeys, onClick: onSelect }}
      onOpenChange={(open) => {
        setMenuOpen(open);
        if (open) setHovered(false);
      }}
      placement={placement}
      trigger={['click']}
    >
      <Tooltip
        onOpenChange={(open) => {
          if (!menuOpen) setHovered(open);
        }}
        open={hovered && !menuOpen}
        title={title}
      >
        {children}
      </Tooltip>
    </Dropdown>
  );
}

/** Click-triggered panel that shares the dropdown behaviour of the language switch. */
export function TippedPopover({
  title,
  open,
  popup,
  onOpenChange,
  placement = 'bottomRight',
  rootClassName,
  alignOffset,
  children,
}: {
  title: string;
  open: boolean;
  popup: ReactElement;
  onOpenChange: (open: boolean) => void;
  placement?: 'bottomLeft' | 'bottomRight';
  rootClassName?: string;
  alignOffset?: number;
  children: ReactElement;
}) {
  const [hovered, setHovered] = useState(false);
  return (
    <Dropdown
      align={alignOffset ? { offset: [alignOffset, 0] } : undefined}
      destroyOnHidden
      onOpenChange={(next) => {
        onOpenChange(next);
        if (next) setHovered(false);
      }}
      open={open}
      placement={placement}
      popupRender={() => popup}
      rootClassName={rootClassName}
      trigger={['click']}
    >
      <Tooltip
        onOpenChange={(next) => {
          if (!open) setHovered(next);
        }}
        open={hovered && !open}
        title={title}
      >
        {children}
      </Tooltip>
    </Dropdown>
  );
}
