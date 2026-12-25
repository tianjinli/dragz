import type { ReactNode } from "react";
import { Drawer, Spin } from "antd";

/**
 * Read-only detail drawer shell shared by account consoles: bordered drawer
 * with a loading overlay while the full record replaces the row snapshot.
 * Pass `null` children when there is nothing to show yet.
 */
export function RecordDetailDrawer({
  open,
  loading,
  title,
  width = 720,
  onClose,
  children,
}: {
  open: boolean;
  loading: boolean;
  title: ReactNode;
  width?: number;
  onClose: () => void;
  children: ReactNode;
}) {
  return (
    <Drawer
      destroyOnHidden
      open={open}
      size={width}
      title={title}
      onClose={onClose}
    >
      {children ? <Spin spinning={loading}>{children}</Spin> : null}
    </Drawer>
  );
}
