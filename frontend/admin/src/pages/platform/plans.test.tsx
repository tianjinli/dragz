import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { message } from "antd";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import i18n from "@/i18n";
import { useAccessStore } from "@/stores/access";

const apiMocks = vi.hoisted(() => ({
  createPlan: vi.fn(),
  listMenusApi: vi.fn(),
  listPlanVersions: vi.fn(),
  listPlans: vi.fn(),
  updatePlan: vi.fn(),
  updatePlanEnabled: vi.fn(),
}));

vi.mock("@/api/platform", () => ({
  createPlan: apiMocks.createPlan,
  listPlanVersions: apiMocks.listPlanVersions,
  listPlans: apiMocks.listPlans,
  updatePlan: apiMocks.updatePlan,
  updatePlanEnabled: apiMocks.updatePlanEnabled,
  updatePlanStatus: apiMocks.updatePlanEnabled,
}));

vi.mock("@/api/system", () => ({
  listMenusApi: apiMocks.listMenusApi,
  listAssignableMenusApi: apiMocks.listMenusApi,
}));

vi.mock("antd", async (importOriginal) => {
  const actual = await importOriginal<typeof import("antd")>();
  return {
    ...actual,
    message: { ...actual.message, success: vi.fn(), info: vi.fn() },
  };
});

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
  version: 1,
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
    apiMocks.listPlanVersions.mockResolvedValue([]);
    apiMocks.createPlan.mockResolvedValue(plan);
    apiMocks.updatePlan.mockResolvedValue({ ...plan, changed: true });
    apiMocks.updatePlanEnabled.mockResolvedValue({ success: true });
  });

  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage("zh-CN");
    vi.clearAllMocks();
  });

  it("shows an unchanged notice when saving without any edits", async () => {
    apiMocks.updatePlan.mockResolvedValue({ ...plan, changed: false });
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());

    fireEvent.click(screen.getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updatePlan).toHaveBeenCalledTimes(1));
    expect(message.info).toHaveBeenCalledWith("套餐未更新");
    expect(message.success).not.toHaveBeenCalled();
  });

  it("shows an updated notice when the save actually changes the plan", async () => {
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());

    fireEvent.click(screen.getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updatePlan).toHaveBeenCalledTimes(1));
    expect(message.success).toHaveBeenCalledWith("套餐已更新");
    expect(message.info).not.toHaveBeenCalled();
  });

  it("renders the plan version column", async () => {
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    expect(screen.getByText("v1")).toBeInTheDocument();
  });

  it("opens the version history drawer with snapshot details", async () => {
    apiMocks.listMenusApi.mockResolvedValue([
      ...menus,
      { id: 201, parentId: 0, name: "Custom page", type: "page", code: "custom_page" },
      { id: 202, parentId: 201, name: "Custom button", type: "button", code: "custom:btn" },
    ]);
    apiMocks.listPlanVersions.mockResolvedValue([
      {
        id: 2,
        version: 2,
        code: "free",
        name: "Free Plus",
        entitlements: [
          { key: "quota.seats", value: "200" },
          { key: "quota.storage_bytes", value: String(20 * GIB) },
          { key: "quota.api_calls", value: "800" },
        ],
        menus: [201, 202, 999],
        seats: 200,
        storageBytes: 20 * GIB,
        createdAt: "2026-12-02T10:20:30+08:00",
        operator: "Admin",
      },
      {
        id: 1,
        version: 1,
        code: "free",
        name: "Free",
        entitlements: [{ key: "quota.seats", value: "100" }],
        menus: [],
        seats: 100,
        storageBytes: 0,
        createdAt: "2026-12-01T10:20:30+08:00",
        operator: "",
      },
    ]);
    render(<PlatformPlansPage />);
    await screen.findByText("Free");

    fireEvent.click(screen.getByRole("button", { name: /版本历史|Version history/i }));

    await waitFor(() => expect(apiMocks.listPlanVersions).toHaveBeenCalledWith(1));
    const drawer = document.querySelector(".ant-drawer") as HTMLElement;
    expect(await within(drawer).findByText("Free Plus")).toBeInTheDocument();
    expect(within(drawer).getByText("v2")).toBeInTheDocument();
    expect(within(drawer).getByText("v1")).toBeInTheDocument();
    expect(within(drawer).getByText("Admin")).toBeInTheDocument();

    expect(drawer.querySelector(".ant-table-header")).toBeTruthy();
    expect(drawer.querySelector(".ant-table-body")).toBeTruthy();

    const row = within(drawer).getByText("Free Plus").closest("tr") as HTMLElement;
    fireEvent.click(within(row).getByRole("button", { name: /查看详情|View detail/i }));

    // The detail replaces the version list in the same drawer (no nested modal).
    await waitFor(() => expect(drawer.querySelector(".ant-table")).toBeNull());
    expect(document.querySelector(".ant-modal")).toBeNull();
    expect(await within(drawer).findByText(/^200$/)).toBeInTheDocument();
    expect(within(drawer).getByText(/20 GB/)).toBeInTheDocument();
    expect(within(drawer).getByText("quota.api_calls")).toBeInTheDocument();
    expect(within(drawer).getByText(/^800$/)).toBeInTheDocument();
    expect(within(drawer).getByText("Custom page")).toBeInTheDocument();
    // Collapsed by default: the child button only renders after expanding.
    expect(within(drawer).queryByText("Custom button")).toBeNull();
    expect(within(drawer).getByText("#999")).toBeInTheDocument();
    // Menus render as a read-only tree: counts, button badge/code, retired tag.
    expect(drawer.querySelector(".menu-bound-tree")).toBeTruthy();
    expect(within(drawer).getByText("1 个页面 · 1 个按钮")).toBeInTheDocument();
    fireEvent.click(within(drawer).getByRole("button", { name: /展开|Expand/i }));
    expect(await within(drawer).findByText("Custom button")).toBeInTheDocument();
    expect(within(drawer).getByText("按钮")).toBeInTheDocument();
    expect(within(drawer).getByText("custom:btn")).toBeInTheDocument();
    expect(within(drawer).getByText("已失效")).toBeInTheDocument();

    // Back returns to the version list.
    fireEvent.click(within(drawer).getByRole("button", { name: /返回列表|Back to list/i }));
    expect(await within(drawer).findByText("Free Plus")).toBeInTheDocument();
    expect(within(drawer).getByText("v2")).toBeInTheDocument();
  });

  it("shows a bound button under its page in history even when the page is not bound", async () => {
    // The edit form allows granting a single button without its page. The
    // history must mirror that tree: the button sits under its page (shown as
    // a structural node) instead of being reparented to the root or ungrouped.
    apiMocks.listMenusApi.mockResolvedValue([
      ...menus,
      { id: 201, parentId: 0, name: "Custom page", type: "page", code: "custom_page" },
      { id: 202, parentId: 201, name: "Custom button", type: "button", code: "custom:btn" },
    ]);
    apiMocks.listPlanVersions.mockResolvedValue([
      {
        id: 3,
        version: 3,
        code: "free",
        name: "Button only",
        entitlements: [],
        menus: [202],
        seats: 0,
        storageBytes: 0,
        createdAt: "2026-12-03T10:20:30+08:00",
        operator: "Admin",
      },
    ]);
    render(<PlatformPlansPage />);
    await screen.findByText("Free");

    fireEvent.click(screen.getByRole("button", { name: /版本历史|Version history/i }));
    await waitFor(() => expect(apiMocks.listPlanVersions).toHaveBeenCalledWith(1));
    const drawer = document.querySelector(".ant-drawer") as HTMLElement;
    const row = within(drawer).getByText("Button only").closest("tr") as HTMLElement;
    fireEvent.click(within(row).getByRole("button", { name: /查看详情|View detail/i }));

    await waitFor(() => expect(drawer.querySelector(".ant-table")).toBeNull());
    // The parent page is present as a structural node, so the button keeps the
    // same hierarchy the edit picker shows. No "ungrouped" bucket is used.
    expect(within(drawer).getByText("Custom page")).toBeInTheDocument();
    expect(drawer.querySelector(".plan-version-group-label")).toBeNull();
    expect(within(drawer).getByText(/0 个页面 · 1 个按钮/)).toBeInTheDocument();
    fireEvent.click(within(drawer).getByRole("button", { name: /展开|Expand/i }));
    expect(await within(drawer).findByText("Custom button")).toBeInTheDocument();
  });

  it("paginates the version history and keeps older versions on later pages", async () => {
    const versions = Array.from({ length: 22 }, (_, index) => {
      const version = 22 - index;
      return {
        id: version,
        version,
        code: "free",
        name: `Free v${version}`,
        entitlements: [],
        menus: [],
        seats: 0,
        storageBytes: 0,
        createdAt: "2026-12-01T10:20:30+08:00",
        operator: "Admin",
      };
    });
    apiMocks.listPlanVersions.mockResolvedValue(versions);
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /版本历史|Version history/i }));
    await waitFor(() => expect(apiMocks.listPlanVersions).toHaveBeenCalledWith(1));

    // Default page size is 20, so v22..v3 sit on page 1 and v2 waits on page 2.
    expect(await screen.findByText("Free v22")).toBeInTheDocument();
    expect(screen.queryByText("Free v2")).toBeNull();
    fireEvent.click(document.querySelector(".ant-pagination-item-2") as HTMLElement);
    expect(await screen.findByText("Free v2")).toBeInTheDocument();
    expect(screen.queryByText("Free v22")).toBeNull();
  });

  it("keeps the version pager visible when every row fits on one page", async () => {
    apiMocks.listPlanVersions.mockResolvedValue([
      {
        id: 1,
        version: 1,
        code: "free",
        name: "Free",
        entitlements: [],
        menus: [],
        seats: 0,
        storageBytes: 0,
        createdAt: "2026-12-01T10:20:30+08:00",
        operator: "Admin",
      },
    ]);
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /版本历史|Version history/i }));
    await waitFor(() => expect(apiMocks.listPlanVersions).toHaveBeenCalledWith(1));

    const drawer = document.querySelector(".ant-drawer") as HTMLElement;
    expect(await within(drawer).findByText("v1")).toBeInTheDocument();
    expect(drawer.querySelector(".ant-pagination")).not.toBeNull();
    expect(drawer.querySelector(".ant-pagination-options-size-changer")).not.toBeNull();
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

  it("drops a bound menu that was retired from the catalog before saving", async () => {
    // Menu 999 is still in the plan binding but absent from the live catalog:
    // submitting it would fail validation with ErrPlanMenuInvalid.
    apiMocks.listPlans.mockResolvedValue([{ ...plan, menus: [12, 999] }]);
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());

    fireEvent.click(screen.getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updatePlan).toHaveBeenCalledTimes(1));
    const saved = apiMocks.updatePlan.mock.calls[0][1];
    expect(saved.menus).toEqual(expect.arrayContaining([12, 5]));
    expect(saved.menus).not.toContain(999);
  });

  it("localizes preset menu and button labels in the plan menu tree", async () => {
    await i18n.changeLanguage("en-US");
    apiMocks.listPlans.mockResolvedValue([{ ...plan, menus: [] }]);
    apiMocks.listMenusApi.mockResolvedValue([
      { id: 5, parentId: 0, name: "工作台", type: "page", code: "dashboard" },
      { id: 73, parentId: 5, name: "新增用户", type: "button", code: "system:user:create" },
    ]);
    render(<PlatformPlansPage />);
    await screen.findByText("Free");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));
    await waitFor(() => expect(document.querySelector(".ant-tree")).toBeTruthy());

    expect(screen.getByText("Dashboard")).toBeInTheDocument();
    expect(screen.queryByText("工作台")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /展开|Expand/i }));
    expect(await screen.findByText("Add User")).toBeInTheDocument();
    expect(screen.queryByText("新增用户")).toBeNull();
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
