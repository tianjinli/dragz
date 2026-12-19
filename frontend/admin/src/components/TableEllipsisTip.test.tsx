import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { TableEllipsisTip } from "./TableEllipsisTip";

afterEach(cleanup);

describe("TableEllipsisTip", () => {
  it("shows the tip only when the text overflows", () => {
    const { container } = render(
      <div style={{ width: 40 }}>
        <TableEllipsisTip title="超长部门名称用于验证省略号">
          超长部门名称用于验证省略号
        </TableEllipsisTip>
      </div>,
    );
    const tip = container.querySelector(
      ".table-panel-ellipsis-tip",
    ) as HTMLSpanElement;
    expect(tip).not.toBeNull();

    Object.defineProperty(tip, "clientWidth", { configurable: true, value: 40 });
    Object.defineProperty(tip, "scrollWidth", {
      configurable: true,
      value: 120,
    });
    fireEvent.mouseEnter(tip);
    expect(screen.getByRole("tooltip")).toHaveTextContent(
      "超长部门名称用于验证省略号",
    );

    fireEvent.mouseLeave(tip);
    expect(screen.queryByRole("tooltip")).toBeNull();

    Object.defineProperty(tip, "scrollWidth", { configurable: true, value: 40 });
    fireEvent.mouseEnter(tip);
    expect(screen.queryByRole("tooltip")).toBeNull();
  });

  it("never opens for the empty-cell placeholder", () => {
    const { container } = render(<TableEllipsisTip title="—">—</TableEllipsisTip>);
    const tip = container.querySelector(
      ".table-panel-ellipsis-tip",
    ) as HTMLSpanElement;
    Object.defineProperty(tip, "clientWidth", { configurable: true, value: 10 });
    Object.defineProperty(tip, "scrollWidth", { configurable: true, value: 40 });
    fireEvent.mouseEnter(tip);
    expect(screen.queryByRole("tooltip")).toBeNull();
  });
});
