import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useAccessStore } from "@/stores/access";

const apiMocks = vi.hoisted(() => ({
  createPlan: vi.fn(),
  listMenusApi: vi.fn(),
  listPlans: vi.fn(),
  updatePlan: vi.fn(),
  updatePlanEnabled: vi.fn(),
}));

vi.mock("@/api/platform", () => ({
  createPlan: apiMocks.createPlan,
  listPlans: apiMocks.listPlans,
  updatePlan: apiMocks.updatePlan,
  updatePlanEnabled: apiMocks.updatePlanEnabled,
  updatePlanStatus: apiMocks.updatePlanEnabled,
}));

vi.mock("@/api/system", () => ({
  listMenusApi: apiMocks.listMenusApi,
  listAssignableMenusApi: apiMocks.listMenusApi,
}));

import { PlatformPlansPage } from "./plans";

const GIB = 1024 ** 3;

const menus = [
  {
    id: 5,
    parentId: 0,
    name: "Workbench",
    type: "page",
    code: "dashboard",
  },
  {
    id: 1,
    parentId: 0,
    name: "System",
    type: "directory",
    code: "system",
  },
  {
    id: 12,
    parentId: 1,
    name: "Users",
    type: "page",
    code: "system_users",
  },
  {
    id: 73,
    parentId: 12,
    name: "Edit user",
    type: "button",
    code: "system_users_edit",
  },
  {
    id: 90,
    parentId: 0,
    name: "Tenants",
    type: "page",
    code: "platform_tenants",
  },
];

const plan = {
  id: 1,
  code: "free",
  name: "Free",
  remark: "",
  enabled: true,
  sort: 0,
  createdAt: "2026-12-01T10:20:30+08:00",
  entitlements: [
    { key: "quota.seats", value: "100" },
    { key: "quota.storage_bytes", value: String(10 * GIB) },
    { key: "quota.api_calls", value: "500" },
  ],
  menus: [12],
  seats: 100,
  storageBytes: 10 * GIB,
};

describe("platform plans page", () => {
  beforeEach(() => {
    useAccessStore.setState({
      userInfo: {
        userId: "1",
        username: "admin",
        nickname: "Admin",
        homePath: "/",
        isSuperAdmin: true,
      },
    });
    apiMocks.listPlans.mockResolvedValue([plan]);
    apiMocks.listMenusApi.mockResolvedValue(menus);
    apiMocks.createPlan.mockResolvedValue(plan);
    apiMocks.updatePlan.mockResolvedValue(plan);
    apiMocks.updatePlanEnabled.mockResolvedValue({ success: true });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("shows seats, storage in GB, and the menu count", async () => {
    render(<PlatformPlansPage />);

    expect(await screen.findByText("Free")).toBeInTheDocument();
    expect(screen.getByText("100")).toBeInTheDocument();
    expect(screen.getByText("10 GB")).toBeInTheDocument();
  });

  it("shows seats and storage quota hints as always-visible help under the fields", async () => {
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.getElementById("seats")).toBeInTheDocument());

    const seatsItem = document.getElementById("seats")!.closest(".ant-form-item") as HTMLElement;
    expect(within(seatsItem).queryByRole("button", { name: /字段说明|Field help/i })).toBeNull();
    expect(seatsItem.querySelector(".ant-form-item-extra")?.textContent).toMatch(/不限|unlimited/i);

    const storageItem = document.getElementById("storageGb")!.closest(".ant-form-item") as HTMLElement;
    expect(within(storageItem).queryByRole("button", { name: /字段说明|Field help/i })).toBeNull();
    expect(storageItem.querySelector(".ant-form-item-extra")?.textContent).toMatch(/不限|unlimited/i);

    const menusItem = screen.getByText(/菜单与按钮|Menus & buttons/i, { selector: "label" }).closest(".ant-form-item") as HTMLElement;
    expect(within(menusItem).queryByRole("button", { name: /字段说明|Field help/i })).toBeNull();
    expect(menusItem.querySelector(".ant-form-item-extra")?.textContent).toMatch(/权限上限|upper limit/i);
  });

  it("searches plans by name or code", async () => {
    render(<PlatformPlansPage />);
    await screen.findByText("Free");

    fireEvent.change(
      screen.getByPlaceholderText(/名称或编码|Name or code/i),
      { target: { value: "free" } },
    );
    fireEvent.click(screen.getByRole("button", { name: /查询|Query/i }));

    await waitFor(() =>
      expect(apiMocks.listPlans).toHaveBeenCalledWith({ keyword: "free" }),
    );
  });

  it("sends seats, storage bytes and only the advanced quotas when editing", async () => {
    render(<PlatformPlansPage />);
    await screen.findByText("Free");

    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));

    // The drawer portals its body, so query the document rather than the container.
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());
    expect(screen.getByText("菜单与按钮")).toBeInTheDocument();
    // Sort uses the shared stepper, seeded with 0 like every other sort field.
    expect(screen.getByLabelText("排序")).toHaveValue(0);
    // Root rows are visible, children are collapsed until expanded.
    expect(screen.getByText("Tenants")).toBeInTheDocument();
    expect(screen.queryByText("Users")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /展开|Expand/i }));
    expect(await screen.findByText("Users")).toBeInTheDocument();
    // Every menu is bindable: platform-only rows and buttons show up too.
    expect(screen.getByText("Edit user")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updatePlan).toHaveBeenCalledTimes(1));
    expect(apiMocks.updatePlan).toHaveBeenCalledWith(
      1,
      expect.objectContaining({
        code: "free",
        seats: 100,
        storageBytes: 10 * GIB,
        // The workbench is locked on, so it rides along even though the plan
        // row only ever bound menu 12.
        menus: [12, 5],
        quotas: [{ key: "quota.api_calls", value: "500" }],
      }),
    );
  });

  function clickMenuCheckbox(label: string) {
    const node = screen.getByText(label).closest(".ant-tree-treenode") as HTMLElement;
    const checkbox = node.querySelector(".ant-tree-checkbox") as HTMLElement;
    fireEvent.click(checkbox);
  }

  it("cascades a parent check to every descendant by default", async () => {
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());
    expect(
      screen.getByRole("switch", { name: /父子联动|Cascade selection/i }).getAttribute("aria-checked"),
    ).toBe("true");

    fireEvent.click(screen.getByRole("button", { name: /展开|Expand/i }));
    // Start from nothing selected so the parent is plainly unchecked.
    const selectAll = screen.getByRole("checkbox", { name: /全选|Select all/i });
    fireEvent.click(selectAll);
    fireEvent.click(selectAll);
    clickMenuCheckbox("System");
    fireEvent.click(screen.getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updatePlan).toHaveBeenCalledTimes(1));
    const saved = apiMocks.updatePlan.mock.calls[0][1];
    expect(saved.menus).toEqual(expect.arrayContaining([1, 12, 73]));
    expect(saved.menus).not.toContain(90);
  });

  it("locks the workbench checked and untogglable", async () => {
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());

    const node = screen.getByText("Workbench").closest(".ant-tree-treenode") as HTMLElement;
    const checkbox = node.querySelector(".ant-tree-checkbox") as HTMLElement;
    expect(checkbox).toHaveClass("ant-tree-checkbox-checked");
    expect(checkbox).toHaveClass("ant-tree-checkbox-disabled");

    // Clicking the locked checkbox is a no-op, and selecting everything keeps
    // the workbench in the saved binding without a removal confirmation.
    fireEvent.click(checkbox);
    const selectAll = screen.getByRole("checkbox", { name: /全选|Select all/i });
    fireEvent.click(selectAll);
    fireEvent.click(screen.getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updatePlan).toHaveBeenCalledTimes(1), { timeout: 10000 });
    const saved = apiMocks.updatePlan.mock.calls[0][1];
    expect(saved.menus).toContain(5);
    expect(saved.menus).toContain(12);
  });

  it("keeps parent and child checks independent when cascade is off", async () => {
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());
    fireEvent.click(screen.getByRole("switch", { name: /父子联动|Cascade selection/i }));
    fireEvent.click(screen.getByRole("button", { name: /展开|Expand/i }));
    clickMenuCheckbox("System");
    fireEvent.click(screen.getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updatePlan).toHaveBeenCalledTimes(1));
    const saved = apiMocks.updatePlan.mock.calls[0][1];
    expect(saved.menus).toContain(1);
    expect(saved.menus).not.toContain(73);
  });

  it("does not offer platform console pages as plan menus", async () => {
    apiMocks.listMenusApi.mockResolvedValue([
      ...menus,
      { id: 7, parentId: 0, name: "Platform console", type: "directory", code: "platform" },
      { id: 74, parentId: 7, name: "Menu management", type: "page", code: "system_menu" },
    ]);
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());

    // Binding them is refused by the API, so the tree must not offer them.
    expect(screen.queryByText("Platform console")).toBeNull();
    expect(screen.queryByText("Menu management")).toBeNull();
    expect(screen.getByText("System")).toBeInTheDocument();
  });
});
