import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useAccessStore } from "@/stores/access";

const apiMocks = vi.hoisted(() => ({
  createPlan: vi.fn(),
  listMenusApi: vi.fn(),
  listPlans: vi.fn(),
  updatePlan: vi.fn(),
  updatePlanStatus: vi.fn(),
}));

vi.mock("@/api/platform", () => ({
  createPlan: apiMocks.createPlan,
  listPlans: apiMocks.listPlans,
  updatePlan: apiMocks.updatePlan,
  updatePlanStatus: apiMocks.updatePlanStatus,
}));

vi.mock("@/api/system", () => ({
  listMenusApi: apiMocks.listMenusApi,
}));

import { PlatformPlansPage } from "./plans";

const GIB = 1024 ** 3;

const menus = [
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
  status: 1,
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
        displayName: "Admin",
        homePath: "/",
        isSuperAdmin: true,
      },
    });
    apiMocks.listPlans.mockResolvedValue([plan]);
    apiMocks.listMenusApi.mockResolvedValue(menus);
    apiMocks.createPlan.mockResolvedValue(plan);
    apiMocks.updatePlan.mockResolvedValue(plan);
    apiMocks.updatePlanStatus.mockResolvedValue({ success: true });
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
    // Every menu is bindable: platform-only rows and buttons show up too.
    expect(screen.getByText("Tenants")).toBeInTheDocument();
    expect(screen.getByText("Edit user")).toBeInTheDocument();
    expect(screen.getByText("Users")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updatePlan).toHaveBeenCalledTimes(1));
    expect(apiMocks.updatePlan).toHaveBeenCalledWith(
      1,
      expect.objectContaining({
        code: "free",
        seats: 100,
        storageBytes: 10 * GIB,
        menus: [12],
        quotas: [{ key: "quota.api_calls", value: "500" }],
      }),
    );
  });
});
