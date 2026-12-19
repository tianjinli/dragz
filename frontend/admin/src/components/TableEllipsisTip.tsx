import { useRef, useState, type ReactNode } from "react";
import { Tooltip } from "antd";
import { EMPTY_CELL } from "@/utils/display";

type TableEllipsisTipProps = {
  /** Full text shown in the tip when the cell is truncated. */
  title?: ReactNode;
  children?: ReactNode;
  className?: string;
};

/**
 * List-cell text tip matching 部门管理 → 部门名称: Ant Design Tooltip +
 * `.table-panel-ellipsis-tip`. The tip opens only when the content is
 * horizontally truncated (`scrollWidth > clientWidth`).
 */
export function TableEllipsisTip({
  title,
  children,
  className,
}: TableEllipsisTipProps) {
  const ref = useRef<HTMLSpanElement>(null);
  const [open, setOpen] = useState(false);
  const tipTitle =
    title == null || title === "" || title === EMPTY_CELL ? undefined : title;

  const measureOverflow = () => {
    const el = ref.current;
    return !!el && tipTitle != null && el.scrollWidth > el.clientWidth + 1;
  };

  return (
    <Tooltip open={open} placement="top" title={tipTitle}>
      <span
        ref={ref}
        className={
          className
            ? `table-panel-ellipsis-tip ${className}`
            : "table-panel-ellipsis-tip"
        }
        onMouseEnter={() => setOpen(measureOverflow())}
        onMouseLeave={() => setOpen(false)}
        onFocus={() => setOpen(measureOverflow())}
        onBlur={() => setOpen(false)}
      >
        {children ?? title}
      </span>
    </Tooltip>
  );
}
