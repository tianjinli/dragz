import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import dayjs from "dayjs";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import i18n from "@/i18n";
import { useAccessStore } from "@/stores/access";

const apiMocks = vi.hoisted(() => ({
  addTenantDomain: vi.fn(),
  cancelTenantPurge: vi.fn(),
  createTenant: vi.fn(),
  listPlans: vi.fn(),
  listTenantDomains: vi.fn(),
  listTenants: vi.fn(),
  removeTenantDomain: vi.fn(),
  scheduleTenantPurge: vi.fn(),
  updateTenant: vi.fn(),
  updateTenantEnabled: vi.fn(),
}));

vi.mock("@/api/platform", () => ({
  addTenantDomain: apiMocks.addTenantDomain,
  cancelTenantPurge: apiMocks.cancelTenantPurge,
  createTenant: apiMocks.createTenant,
  listPlans: apiMocks.listPlans,
  listTenantDomains: apiMocks.listTenantDomains,
  listTenants: apiMocks.listTenants,
  removeTenantDomain: apiMocks.removeTenantDomain,
  scheduleTenantPurge: apiMocks.scheduleTenantPurge,
  updateTenant: apiMocks.updateTenant,
  updateTenantEnabled: apiMocks.updateTenantEnabled,
  updateTenantStatus: apiMocks.updateTenantEnabled,
}));

import { PlatformTenantsPage } from "./tenants";

const tenant = {
  id: 2,
  code: "acme",
  name: "Acme",
  enabled: true,
  remark: "note",
  slug: "acme",
  planId: 1,
  planName: "Free",
  subscriptionStatus: "active",
  expiresAt: "2027-01-01T00:00:00+08:00",
  seatsUsed: 3,
  seatsLimit: 100,
};

// NameTags renders a hidden measuring copy of every tag; only count the
// visible one so text queries stay unambiguous.
function expectVisibleTag(scope: HTMLElement, text: string) {
  const matches = within(scope).getAllByText(text);
  expect(
    matches.some((node) => !node.closest(".list-tag-measure")),
  ).toBe(true);
}

describe("platform tenants page", () => {
  beforeEach(() => {
    vi.stubEnv("MODE", "development");
    useAccessStore.setState({
      userInfo: {
        userId: "1",
        username: "admin",
        nickname: "Admin",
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
    apiMocks.listTenantDomains.mockResolvedValue([]);
    apiMocks.createTenant.mockResolvedValue({
      tenant: { ...tenant, id: 7 },
      inviteToken: "invite-token-once",
    });
    apiMocks.updateTenantEnabled.mockResolvedValue({ success: true });
    apiMocks.listPlans.mockResolvedValue([
      {
        id: 1,
        code: "free",
        name: "Free",
        remark: "",
        enabled: true,
        sort: 0,
        entitlements: [],
        menus: [1],
        seats: 100,
        storageBytes: 0,
      },
    ]);
  });

  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage("zh-CN");
    vi.clearAllMocks();
    vi.unstubAllEnvs();
  });

  it("loads tenants with name, plan and expiry", async () => {
    render(<PlatformTenantsPage />);

    expect(await screen.findByText("Acme")).toBeInTheDocument();
    expect(apiMocks.listTenants).toHaveBeenCalledWith({
      keyword: "",
      status: undefined,
      page: 1,
      pageSize: 20,
    });
    expect(screen.getByText("Free")).toBeInTheDocument();
    expect(screen.getAllByText("acme").length).toBeGreaterThan(0);
  });

  it("shows the primary slug and every custom domain in the list", async () => {
    apiMocks.listTenants.mockResolvedValue({
      items: [
        {
          ...tenant,
          slug: "acme-main",
          domains: ["billing.example.com", "shop.example.com:5280"],
        },
      ],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");

    const row = screen.getByText("Acme").closest("tr")!;
    expectVisibleTag(row, "acme-main");
    expectVisibleTag(row, "billing.example.com");
    expectVisibleTag(row, "shop.example.com:5280");
  });

  it("shows an em dash in the domain cell when a tenant has no domains", async () => {
    apiMocks.listTenants.mockResolvedValue({
      items: [{ ...tenant, slug: undefined, domains: [] }],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    render(<PlatformTenantsPage />);
    const row = (await screen.findByText("Acme")).closest("tr")!;
    const headers = screen.getAllByRole("columnheader");
    const domainIndex = headers.findIndex((header) => /域名|Domain/i.test(header.textContent ?? ""));
    const cells = row.querySelectorAll("td");
    expect(cells[domainIndex].textContent).toBe("—");
  });

  it("shows only edit and schedule-purge actions", async () => {
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");

    expect(screen.getByRole("button", { name: /编辑|Edit/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /计划清除|Schedule purge/i })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /订阅|Subscription/i })).toBeNull();
    expect(screen.queryByRole("button", { name: /模拟登录|Impersonate/i })).toBeNull();
  });

  it("schedules a purge from an inline popconfirm named after the tenant", async () => {
    apiMocks.scheduleTenantPurge.mockResolvedValue({ success: true, days: 7 });
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");

    fireEvent.click(screen.getByRole("button", { name: /计划清除|Schedule purge/i }));

    expect(await screen.findByText("计划清除「Acme」")).toBeInTheDocument();
    // The user-management delete dialog is a Popconfirm anchored to the row
    // action, not a centred Modal.confirm.
    expect(screen.queryByRole("dialog")).toBeNull();
    const popover = document.querySelector(".ant-popover");
    expect(popover).not.toBeNull();
    expect(popover!.classList.contains("tenant-purge-popconfirm")).toBe(true);
    // Ant Design inserts a space between two CJK characters in buttons.
    fireEvent.click(
      within(popover as HTMLElement).getByRole("button", { name: /确\s*定/ }),
    );

    await waitFor(() =>
      expect(apiMocks.scheduleTenantPurge).toHaveBeenCalledWith(2, expect.any(Number)),
    );
  });

  it("quotes the tenant name in the English schedule-purge title", async () => {
    await i18n.changeLanguage("en-US");
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");

    fireEvent.click(screen.getByRole("button", { name: /Schedule purge/i }));
    expect(await screen.findByText('Schedule purge for "Acme"')).toBeInTheDocument();
  });

  it("has no purge column or tag when no purge is scheduled", async () => {
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    expect(screen.queryByRole("columnheader", { name: "清除时间" })).toBeNull();
    expect(screen.queryByText(/待清除|Pending/i)).toBeNull();
    expect(screen.getByRole("button", { name: /计划清除|Schedule purge/i })).toBeInTheDocument();
  });

  it("shows a pending-delete tag beside the name with cancel and tooltip", async () => {
    apiMocks.listTenants.mockResolvedValue({
      items: [
        {
          ...tenant,
          purgeStatus: "pending_delete",
          purgeAfter: "2026-12-20T00:00:00+08:00",
        },
      ],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    render(<PlatformTenantsPage />);
    const nameCell = (await screen.findByText("Acme")).closest("td");
    expect(nameCell).not.toBeNull();
    const tag = within(nameCell!).getByText(/待清除|Pending/i);
    expect(tag).toBeInTheDocument();
    expect(screen.queryByRole("columnheader", { name: "清除时间" })).toBeNull();
    expect(screen.queryByRole("button", { name: /计划清除|Schedule purge/i })).toBeNull();
    expect(within(nameCell!).queryByRole("button", { name: /取消清除|Cancel purge/i })).toBeNull();
    const cells = nameCell!.closest("tr")!.querySelectorAll("td");
    expect(within(cells[cells.length - 1] as HTMLElement).getByRole("button", {
      name: /取消清除|Cancel purge/i,
    })).toBeInTheDocument();

    fireEvent.mouseEnter(tag);
    expect(await screen.findByText(/将于 .* 清除|Scheduled for /i)).toBeInTheDocument();
  });

  it("toggles status for a non-default tenant", async () => {
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    const row = screen.getByText("Acme").closest("tr")!;
    const toggle = within(row).getByRole("switch");
    expect(toggle).not.toBeDisabled();

    // 停用需二次确认：弹窗说明整租户将被锁定，确认后才调用接口。
    fireEvent.click(toggle);
    const confirmDialog = await screen.findByRole("dialog");
    expect(screen.getByText(/无法访问系统/)).toBeInTheDocument();

    // antd 会在两个汉字的按钮文案里插一个空格（"确 定"），所以用正则匹配。
    fireEvent.click(await within(confirmDialog).findByRole("button", { name: /确\s*定/ }));
    await waitFor(() =>
      expect(apiMocks.updateTenantEnabled).toHaveBeenCalledWith(2, false),
    );
    // 等 Modal.confirm 自行卸载完成再结束用例：cleanup 与 antd 的异步卸载
    // 竞争同一棵 DOM 树会抛 NotFoundError，并阻断后续用例。
    await waitFor(() => expect(document.querySelector(".ant-modal-root")).toBeNull());
  });

  it("cancels a pending purge automatically when enabling a tenant", async () => {
    apiMocks.listTenants.mockResolvedValue({
      items: [
        {
          ...tenant,
          enabled: false,
          purgeStatus: "pending_delete",
          purgeAfter: "2026-12-20T00:00:00+08:00",
        },
      ],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    apiMocks.updateTenantEnabled.mockResolvedValue({ success: true, purgeCancelled: true });
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    const row = screen.getByText("Acme").closest("tr")!;
    fireEvent.click(within(row).getByRole("switch"));
    await waitFor(() =>
      expect(apiMocks.updateTenantEnabled).toHaveBeenCalledWith(2, true),
    );
    expect(await screen.findByText(/已启用租户并取消计划清除|Tenant enabled and scheduled purge cancelled/i))
      .toBeInTheDocument();
  });

  it("keeps the default tenant status locked", async () => {
    apiMocks.listTenants.mockResolvedValue({
      items: [{ ...tenant, id: 1, code: "default", name: "Default tenant", enabled: true }],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    render(<PlatformTenantsPage />);
    await screen.findByText("Default tenant");
    const row = screen.getByText("Default tenant").closest("tr")!;
    expect(within(row).getByRole("switch")).toBeDisabled();
    expect(apiMocks.updateTenantEnabled).not.toHaveBeenCalled();
  });

  it("renders empty cells with an em dash placeholder", async () => {
    apiMocks.listTenants.mockResolvedValue({
      items: [{ ...tenant, planName: undefined, slug: undefined, remark: undefined, expiresAt: null }],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    render(<PlatformTenantsPage />);
    const row = (await screen.findByText("Acme")).closest("tr");
    expect(row).not.toBeNull();
    expect(row!.textContent).toContain("—");
  });

  it("uses a horizontal form with a remark placeholder and no code field when editing", async () => {
    apiMocks.listTenantDomains.mockResolvedValue([
      {
        id: 9,
        tenantId: 2,
        host: "old.example.com",
        isPrimary: false,
        createdAt: "2026-01-01T00:00:00Z",
      },
    ]);
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));

    const dialog = await screen.findByRole("dialog");
    expect(dialog.querySelector("form.ant-form-vertical")).not.toBeNull();
    expect(within(dialog).queryByText(/编码|Code/i)).toBeNull();
    expect(within(dialog).getByLabelText(/备注|Remark/i)).toBeInTheDocument();
    expect(within(dialog).queryByPlaceholderText("请输入备注")).toBeNull();
    expect(within(dialog).getByText("acme")).toBeInTheDocument();
    expect(within(dialog).getByText("old.example.com")).toBeInTheDocument();
    expect((within(dialog).getByRole("textbox", { name: /过期时间|Expires at/i }) as HTMLInputElement).value)
      .toMatch(/^\d{4}-\d{2}-\d{2}$/);
  });

  it("fills a date-only expiry from the separate subscription preset button", async () => {
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    fireEvent.click(screen.getByRole("button", { name: /新增|Add/i }));

    const dialog = await screen.findByRole("dialog");
    expect(dialog.querySelector("form.ant-form-vertical")).not.toBeNull();
    expect(within(dialog).getByText(/编码|Code/i)).toBeInTheDocument();
    // The preset button lives outside the picker; the picker keeps its calendar icon.
    expect(dialog.querySelector(".tenant-expiry-control .ant-picker")).not.toBeNull();
    expect(dialog.querySelector(".ant-picker .tenant-expiry-preset")).toBeNull();
    const expiry = within(dialog).getByRole("textbox", { name: /过期时间|Expires at/i }) as HTMLInputElement;
    expect(expiry.value).toMatch(/^\d{4}-\d{2}-\d{2}$/);

    fireEvent.click(within(dialog).getByRole("button", { name: /按订阅期限设置过期时间|Set expiry/i }));
    expect(await screen.findByText(/7天试用|7-day trial/i)).toBeInTheDocument();
    expect(screen.getByText(/1月订阅|1-month subscription/i)).toBeInTheDocument();
    expect(screen.getByText(/1季订阅|1-quarter subscription/i)).toBeInTheDocument();
    expect(screen.getByText(/1年订阅|1-year subscription/i)).toBeInTheDocument();
    expect(screen.getByText(/2年订阅|2-year subscription/i)).toBeInTheDocument();
    expect(screen.getByText(/永久订阅|Lifetime subscription/i)).toBeInTheDocument();
    fireEvent.click(screen.getByText(/永久订阅|Lifetime subscription/i));
    expect(expiry.value).toBe("2999-12-31");

    fireEvent.change(within(dialog).getByLabelText(/^名称$|Name/i), { target: { value: "Acme 2" } });
    fireEvent.change(within(dialog).getByLabelText(/^编码$|Code/i), { target: { value: "acme2" } });
    fireEvent.change(within(dialog).getByLabelText(/管理员邮箱|Admin email/i, { selector: "input" }), {
      target: { value: "admin@acme.test" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.createTenant).toHaveBeenCalled());
    expect(apiMocks.createTenant.mock.calls[0][0].expiresAt)
      .toMatch(/T00:00:00[+-]\d{2}:\d{2}$/);
    expect(apiMocks.createTenant.mock.calls[0][0].adminEmail).toBe("admin@acme.test");
  });

  it("requires the admin email before creating a tenant", async () => {
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    fireEvent.click(screen.getByRole("button", { name: /新增|Add/i }));

    const dialog = await screen.findByRole("dialog");
    const adminEmailInput = within(dialog).getByLabelText(/管理员邮箱|Admin email/i, { selector: "input" });
    const adminEmailItem = adminEmailInput.closest(".ant-form-item") as HTMLElement;
    expect(within(adminEmailItem).queryByRole("button", { name: /字段说明|Field help/i })).toBeNull();
    expect(adminEmailItem.querySelector(".ant-form-item-extra")).toBeNull();
    fireEvent.change(within(dialog).getByLabelText(/^名称$|Name/i), { target: { value: "Acme 2" } });
    fireEvent.change(within(dialog).getByLabelText(/^编码$|Code/i), { target: { value: "acme2" } });
    fireEvent.click(within(dialog).getByRole("button", { name: /保存|Save/i }));

    expect(await within(dialog).findByText("请填写管理员邮箱")).toBeInTheDocument();
    expect(apiMocks.createTenant).not.toHaveBeenCalled();
    expect(screen.queryByText("邀请已创建")).toBeNull();
  });

  it("shows the invite link in development mode and reports mail delivery", async () => {
    apiMocks.createTenant.mockResolvedValue({
      tenant: { ...tenant, id: 7 },
      inviteToken: "invite-token-once",
      inviteDelivery: "sent",
    });
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    fireEvent.click(screen.getByRole("button", { name: /新增|Add/i }));

    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/^名称$|Name/i), { target: { value: "Acme 2" } });
    fireEvent.change(within(dialog).getByLabelText(/^编码$|Code/i), { target: { value: "acme2" } });
    fireEvent.change(within(dialog).getByLabelText(/管理员邮箱|Admin email/i, { selector: "input" }), {
      target: { value: "admin@acme.test" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: /保存|Save/i }));

    expect(await screen.findByText(/邀请邮件发送状态/)).toHaveTextContent("已发送");
    expect(await screen.findByText("邀请已创建")).toBeInTheDocument();
  });

  it("hides the invite link outside development mode", async () => {
    vi.stubEnv("MODE", "production");
    apiMocks.createTenant.mockResolvedValue({
      tenant: { ...tenant, id: 7 },
      inviteToken: "invite-token-once",
      inviteDelivery: "sent",
    });
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    fireEvent.click(screen.getByRole("button", { name: /新增|Add/i }));

    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/^名称$|Name/i), { target: { value: "Acme 2" } });
    fireEvent.change(within(dialog).getByLabelText(/^编码$|Code/i), { target: { value: "acme2" } });
    fireEvent.change(within(dialog).getByLabelText(/管理员邮箱|Admin email/i, { selector: "input" }), {
      target: { value: "admin@acme.test" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: /保存|Save/i }));

    expect(await screen.findByText(/邀请邮件发送状态/)).toHaveTextContent("已发送");
    expect(screen.queryByText("邀请已创建")).toBeNull();
  });

  it("supports a 7-day trial preset and multiple domains on create", async () => {
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    fireEvent.click(screen.getByRole("button", { name: /新增|Add/i }));

    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: /按订阅期限设置过期时间|Set expiry/i }));
    fireEvent.click(await screen.findByText(/7天试用|7-day trial/i));
    expect((within(dialog).getByRole("textbox", { name: /过期时间|Expires at/i }) as HTMLInputElement).value)
      .toBe(dayjs().add(7, "day").format("YYYY-MM-DD"));

    const domainInput = within(dialog).getByRole("combobox", { name: /域名|Domain/i }) as HTMLInputElement;
    expect(within(dialog).queryByText("请输入域名")).toBeNull();
    const domainItem = domainInput.closest(".ant-form-item") as HTMLElement;
    expect(within(domainItem).queryByRole("button", { name: /字段说明|Field help/i })).toBeNull();
    expect(domainItem.querySelector(".ant-form-item-extra")?.textContent).toMatch(/可选端口|optional port/i);
    fireEvent.change(domainInput, { target: { value: "acme2," } });
    fireEvent.change(domainInput, { target: { value: "alias.example.com:5280," } });
    fireEvent.change(domainInput, { target: { value: "192.168.1.1:5280," } });
    fireEvent.change(domainInput, { target: { value: "[::1]:5280," } });
    expect(within(dialog).getByText("acme2")).toBeInTheDocument();
    expect(within(dialog).getByText("alias.example.com:5280")).toBeInTheDocument();
    expect(within(dialog).getByText("192.168.1.1:5280")).toBeInTheDocument();
    expect(within(dialog).getByText("[::1]:5280")).toBeInTheDocument();

    fireEvent.change(within(dialog).getByLabelText(/^名称$|Name/i), { target: { value: "Acme 2" } });
    fireEvent.change(within(dialog).getByLabelText(/^编码$|Code/i), { target: { value: "acme2code" } });
    fireEvent.change(within(dialog).getByLabelText(/管理员邮箱|Admin email/i, { selector: "input" }), {
      target: { value: "admin@acme.test" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.createTenant).toHaveBeenCalled());
    expect(apiMocks.createTenant.mock.calls[0][0].slug).toBe("acme2");
    expect(apiMocks.createTenant.mock.calls[0][0].adminEmail).toBe("admin@acme.test");
    expect(apiMocks.addTenantDomain).toHaveBeenCalledWith(7, "alias.example.com:5280");
    expect(apiMocks.addTenantDomain).toHaveBeenCalledWith(7, "192.168.1.1:5280");
    expect(apiMocks.addTenantDomain).toHaveBeenCalledWith(7, "[::1]:5280");
  });

  it("clears the slug when its tag is removed on edit, without re-deriving it from a host", async () => {
    apiMocks.listTenantDomains.mockResolvedValue([
      {
        id: 9,
        tenantId: 2,
        host: "baidu.com",
        isPrimary: false,
        createdAt: "2026-01-01T00:00:00Z",
      },
    ]);
    apiMocks.updateTenant.mockResolvedValue({ ...tenant, slug: "" });
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));

    const dialog = await screen.findByRole("dialog");
    // The domain field initially holds [slug, ...hosts] = ["acme", "baidu.com"].
    const acmeTag = within(dialog).getByText("acme");
    const removeButton = acmeTag.closest(".ant-select-selection-item")!.querySelector(".ant-select-selection-item-remove")!;
    fireEvent.click(removeButton);
    fireEvent.click(within(dialog).getByRole("button", { name: /保存|Save/i }));

    await waitFor(() => expect(apiMocks.updateTenant).toHaveBeenCalled());
    // Removing the slug tag must clear slug, not re-derive "acme" from "baidu.com".
    expect(apiMocks.updateTenant.mock.calls[0][1].slug).toBe("");
    // The remaining host is still present, so it is neither removed nor re-added.
    expect(apiMocks.removeTenantDomain).not.toHaveBeenCalled();
    expect(apiMocks.addTenantDomain).not.toHaveBeenCalled();
  });

  it("adds a domain from the edit drawer without dropping existing ones", async () => {
    apiMocks.listTenantDomains.mockResolvedValue([
      {
        id: 9,
        tenantId: 2,
        host: "old.example.com",
        isPrimary: false,
        createdAt: "2026-01-01T00:00:00Z",
      },
    ]);
    render(<PlatformTenantsPage />);
    await screen.findByText("Acme");
    fireEvent.click(screen.getByRole("button", { name: /编辑|Edit/i }));

    const dialog = await screen.findByRole("dialog");
    const domainInput = within(dialog).getByRole("combobox", { name: /域名|Domain/i }) as HTMLInputElement;
    fireEvent.change(domainInput, { target: { value: "new.example.com," } });
    fireEvent.click(within(dialog).getByRole("button", { name: /保存|Save/i }));

    await waitFor(() =>
      expect(apiMocks.addTenantDomain).toHaveBeenCalledWith(2, "new.example.com"),
    );
    expect(apiMocks.removeTenantDomain).not.toHaveBeenCalled();
  });
});
