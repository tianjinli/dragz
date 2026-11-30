import { useState, type ReactElement, type ReactNode } from "react";
import { Button, Tooltip } from "antd";
import { Maximize2, Minimize2, RotateCw, Search } from "lucide-react";
import { useTranslation } from "react-i18next";
import { NoticeRealtimeAlerts } from "@/components/NoticeRealtimeAlerts";

export interface ListPagePanelProps {
  title?: ReactNode;
  /** Optional group/filter tabs rendered flush atop the list surface. */
  headerTabs?: ReactNode;
  toolbar?: { actions?: ReactNode; onRefresh?: () => void; search?: ReactNode };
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
  const [fullscreen, setFullscreen] = useState(false);
  const [searchVisible, setSearchVisible] = useState(true);

  return (
    <div
      className={`list-table-render-wrapper ${fullscreen ? "is-fullscreen" : ""}`}
    >
      {/* Urgent marquee sits directly above the search-conditions panel. */}
      {toolbar?.search ? <NoticeRealtimeAlerts /> : null}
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
                {toolbar?.onRefresh ? (
                  <Tooltip title={t("common.refresh")}>
                    <Button
                      type="text"
                      aria-label={t("common.refresh")}
                      icon={<RotateCw size={15} />}
                      onClick={toolbar.onRefresh}
                    />
                  </Tooltip>
                ) : null}
                <Tooltip
                  title={fullscreen ? t("common.exitFullscreen") : t("common.fullscreen")}
                >
                  <Button
                    type="text"
                    aria-label={fullscreen ? t("common.exitFullscreen") : t("common.fullscreen")}
                    icon={
                      fullscreen ? (
                        <Minimize2 size={15} />
                      ) : (
                        <Maximize2 size={15} />
                      )
                    }
                    onClick={() => setFullscreen((value) => !value)}
                  />
                </Tooltip>
              </div>
            </div>
          </div>
        ) : null}
        <div className="list-table-main-wrapper">{children}</div>
      </div>
    </div>
  );
}
