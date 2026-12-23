import { useState, type ReactElement, type ReactNode } from "react";
import { Button, Tooltip } from "antd";
import { Search } from "lucide-react";
import { useTranslation } from "react-i18next";
import { listBanners } from "@/plugins/registry";
import { usePluginsStore } from "@/stores/plugins";

export interface ListPagePanelProps {
  title?: ReactNode;
  /** Optional group/filter tabs rendered flush atop the list surface. */
  headerTabs?: ReactNode;
  toolbar?: {
    actions?: ReactNode;
    /** Extra tool buttons rendered at the end of the toolbar. */
    afterTools?: ReactNode;
    search?: ReactNode;
  };
  children: ReactNode;
}

/** Page layout and toolbar, independent of the Table API. */
export function ListPagePanel({
  title: listTitle,
  headerTabs,
  toolbar,
  children,
}: ListPagePanelProps): ReactElement {
  const { t } = useTranslation();
  // Re-render when plugin enablement changes so plugin banners (urgent notice
  // marquee) hide as soon as their plugin is disabled.
  usePluginsStore((state) => state.enabled);
  const [searchVisible, setSearchVisible] = useState(true);

  return (
    <div className="list-table-render-wrapper">
      {/* Plugin banners (e.g. the urgent notice marquee) sit directly above the search panel. */}
      {toolbar?.search ? listBanners().map((Banner, index) => <Banner key={index} />) : null}
      {toolbar?.search && searchVisible ? (
        <div role="search" className="list-table-toolbar-search">
          {toolbar.search}
        </div>
      ) : null}
      <div className="list-table-panel">
        {headerTabs ? (
          <div className="list-table-panel-tabs">{headerTabs}</div>
        ) : null}
        {listTitle || toolbar ? (
          <div className="list-table-panel-header">
            <div className="list-table-panel-title">{listTitle}</div>
            <div className="list-table-panel-actions">
              <div className="list-table-toolbar-actions">
                {toolbar?.actions}
              </div>
              <div className="list-table-toolbar-tools">
                {toolbar?.search ? (
                  <Tooltip
                    title={searchVisible ? t("common.hideSearch") : t("common.showSearch")}
                  >
                    <Button
                      type="text"
                      aria-label={searchVisible ? t("common.hideSearch") : t("common.showSearch")}
                      icon={<Search size={15} />}
                      onClick={() => setSearchVisible((value) => !value)}
                    />
                  </Tooltip>
                ) : null}
                {toolbar?.afterTools}
              </div>
            </div>
          </div>
        ) : null}
        <div className="list-table-main-wrapper">{children}</div>
      </div>
    </div>
  );
}
