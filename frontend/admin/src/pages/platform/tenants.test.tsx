import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useAccessStore } from "@/stores/access";

const apiMocks = vi.hoisted(() => ({
  addTenantDomain: vi.fn(),
  cancelTenantPurge: vi.fn(),
  createTenant: vi.fn(),
  exportTenant: vi.fn(),
  impersonateTenant: vi.fn(),
  listPlans: vi.fn(),
  listTenantDomains: vi.fn(),
  listTenants: vi.fn(),
  removeTenantDomain: vi.fn(),
  scheduleTenantPurge: vi.fn(),
  updateTenant: vi.fn(),
  updateTenantSlug: vi.fn(),
  updateTenantStatus: vi.fn(),
  updateTenantSubscription: vi.fn(),
  verifyTenantDomain: vi.fn(),
}));

vi.mock("@/api/platform", () => ({ ...apiMocks }));

import { PlatformTenantsPage } from "./tenants";

const tenant = {
  id: 1,
  code: "default",
  name: "Default tenant",
  status: 1,
  remark: "",
  slug: "default",
  planId: 1,
  planName: "Free",
  subscriptionStatus: "trial",
  seatsUsed: 3,
  seatsLimit: 100,
};

describe("platform tenants page", () => {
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
    apiMocks.listTenants.mockResolvedValue({
      items: [tenant],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    apiMocks.listPlans.mockResolvedValue([
      { id: 1, code: "free", name: "Free", remark: "", status: 1, sort: 0, entitlements: [], menus: [1], seats: 100, storageBytes: 0 },
    ]);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("loads one server page and renders plan, subscription and seat usage", async () => {
    render(<PlatformTenantsPage />);

    expect(await screen.findByText("Default tenant")).toBeInTheDocument();
    expect(apiMocks.listTenants).toHaveBeenCalledWith({
      keyword: "",
      page: 1,
      pageSize: 20,
    });
    expect(screen.getByText("Free")).toBeInTheDocument();
    expect(screen.getByText("3 / 100")).toBeInTheDocument();
  });

  it("reloads page one with the typed keyword", async () => {
    render(<PlatformTenantsPage />);
    await screen.findByText("Default tenant");

    fireEvent.change(screen.getByPlaceholderText(/搜索名称或编码|Search name or code/i), {
      target: { value: "acme" },
    });
    apiMocks.listTenants.mockResolvedValue({
      items: [{ ...tenant, id: 2, name: "Acme", seatsUsed: 1 }],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    // Enter applies the keyword, the same as the toolbar search button.
    fireEvent.keyDown(screen.getByPlaceholderText(/搜索名称或编码|Search name or code/i), {
      key: "Enter",
      code: "Enter",
    });

    await waitFor(() =>
      expect(apiMocks.listTenants).toHaveBeenLastCalledWith({
        keyword: "acme",
        page: 1,
        pageSize: 20,
      }),
    );
    expect(await screen.findByText("Acme")).toBeInTheDocument();
  });
});
