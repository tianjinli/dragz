import { ListPagePanel } from "@/components/ListPagePanel";
import { resolveSearchDateRangeValue } from "@/components/searchDateRange";
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from "react";
import {
  Button,
  Card,
  DatePicker,
  Input,
  Select,
  Space,
  Tooltip,
  type TableColumnsType,
} from "antd";
import type { Dayjs } from "dayjs";
import { RotateCcw, Search } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { ResourceRecord } from "@/api/system";
import { allFieldPlaceholder } from "@/utils/placeholders";
import {
  disabledRowCheckboxProps,
  isDisabledRow,
  listRowClassName,
  normalizeListColumns,
} from "@/utils/table-columns";
import { TablePanel } from "./TablePanel";
import { Page } from "./Page";
import { actionColumnWidth, TableActionGroup } from "./TableActionGroup";

export interface RowAction {
  danger?: boolean;
  /**
   * Destructive confirm shows *what* is being deleted. Computed per row —
   * without it the dialog falls back to a generic "确定删除吗？".
   */
  confirmName?: (row: ResourceRecord) => string;
  /** Full confirm title for non-delete destructive actions (e.g. 强制下线). */
  confirmTitle?: (row: ResourceRecord) => string;
  /** Confirm description; overrides the generic "delete" description. */
  confirmDescription?: string;
  hidden?: (row: ResourceRecord) => boolean;
  icon: ReactNode;
  /** Force this action into the 「更多」overflow menu. */
  inMore?: boolean;
  label: string;
  onClick: (
    row: ResourceRecord,
    reload: () => Promise<void>,
  ) => void | Promise<void>;
}

export interface DataTableSelectOption {
  label: string;
  value: string | number | boolean;
  /** Applied to the dropdown option row (e.g. highlight background). */
  className?: string;
  style?: CSSProperties;
}

/** Search controls for DataTablePage (mirrors ResourceCrudPage filter shapes). */
export interface DataTableSearchFilter {
  key: string;
  label: string;
  placeholder?: string;
  width?: number;
  type?: "text" | "dateRange" | "select";
  /** Query-param keys written for the lower / upper bounds of a date range. */
  rangeKeys?: [string, string];
  options?: DataTableSelectOption[];
  /** Custom dropdown option content; selected value still displays `label`. */
  optionRender?: (option: DataTableSelectOption) => ReactNode;
}

export type DataTableQuery = {
  keyword: string;
  page: number;
  pageSize: number;
  filters: Record<string, unknown>;
};

/** 多选状态：当前选中的行 id 与清空回调，供页面工具栏渲染批量操作。 */
export interface DataTableSelection {
  selectedKeys: number[];
  clear: () => void;
}

const EMPTY_FILTER_VALUES: Record<string, unknown> = {};

export function DataTablePage({
  actions = [],
  columns,
  loadData,
  paged = true,
  title,
  listTitle,
  extra,
  searchFilters = [],
  hideKeyword = false,
  showAllActions = false,
  selectable = false,
  selectionActions,
  initialFilterValues = EMPTY_FILTER_VALUES,
  keywordPlaceholder,
  rowKey = "id",
}: {
  actions?: RowAction[];
  columns: TableColumnsType<ResourceRecord>;
  extra?: React.ReactNode;
  loadData: (
    query: DataTableQuery,
  ) => Promise<ResourceRecord[] | { items: ResourceRecord[]; total?: number }>;
  paged?: boolean;
  title: string;
  /**
   * Replaces the default "{{title}} list" card header, for lists whose heading
   * is not just the page title (e.g. 「job · handler」 execution logs).
   */
  listTitle?: string;
  searchFilters?: DataTableSearchFilter[];
  /** Hide the generic keyword box when the page uses named search fields. */
  hideKeyword?: boolean;
  /** Paint every row action as an icon instead of folding the tail into 「更多」. */
  showAllActions?: boolean;
  /** Render a leading checkbox column and track selected row keys. */
  selectable?: boolean;
  /** Toolbar node fed with the current selection; only used when selectable. */
  selectionActions?: (selection: DataTableSelection) => ReactNode;
  /** Seed staged filter values (and apply them on the first load). When the
   *  prop identity changes afterwards (e.g. a deep-link re-click), the filters
   *  are re-applied and the table reloads. Must be a stable/memoized value. */
  initialFilterValues?: Record<string, unknown>;
  /** Placeholder for the keyword box; defaults to the generic 「关键词」. */
  keywordPlaceholder?: string;
  /** Unique row key field; defaults to "id". Unified trails may use a composite key. */
  rowKey?: string;
}) {
  const { t } = useTranslation();
  const staged = searchFilters.length > 0;
  const [keyword, setKeyword] = useState("");
  const [searchKeyword, setSearchKeyword] = useState("");
  const [filterValues, setFilterValues] = useState<Record<string, unknown>>(
    initialFilterValues,
  );
  const [searchFilterValues, setSearchFilterValues] = useState<
    Record<string, unknown>
  >(initialFilterValues);
  const [searchFilterEpoch, setSearchFilterEpoch] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [items, setItems] = useState<ResourceRecord[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [selectedRowKeys, setSelectedRowKeys] = useState<number[]>([]);
  const clearSelection = useCallback(() => setSelectedRowKeys([]), []);
  const seedMountedRef = useRef(false);

  // 外部种子变化（如小铃铛深链重复点击）时重新套用筛选并回到第一页触发加载
  useEffect(() => {
    if (!seedMountedRef.current) {
      seedMountedRef.current = true;
      return;
    }
    if (Object.keys(initialFilterValues).length === 0) return;
    setSearchFilterValues((previous) => ({
      ...previous,
      ...initialFilterValues,
    }));
    setFilterValues((previous) => ({ ...previous, ...initialFilterValues }));
    setPage(1);
  }, [initialFilterValues]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const data = await loadData({
        keyword,
        page,
        pageSize,
        filters: filterValues,
      });
      const rows = Array.isArray(data) ? data : data.items;
      setItems(rows);
      setTotal(Array.isArray(data) ? data.length : (data.total ?? rows.length));
    } finally {
      setLoading(false);
    }
  }, [filterValues, keyword, loadData, page, pageSize]);

  useEffect(() => {
    void load();
  }, [load]);

  const applyStagedSearch = useCallback(() => {
    setKeyword(searchKeyword);
    setFilterValues(() => {
      const next: Record<string, unknown> = {};
      searchFilters.forEach((filter) => {
        const value = searchFilterValues[filter.key];
        if (filter.type === "dateRange") {
          const [fromKey, toKey] = filter.rangeKeys || [
            `${filter.key}From`,
            `${filter.key}To`,
          ];
          const range = value as [Dayjs | null, Dayjs | null] | null;
          if (range?.[0] && range?.[1]) {
            next[fromKey] = range[0].startOf("day").toISOString();
            next[toKey] = range[1].endOf("day").toISOString();
          }
          return;
        }
        if (value === undefined || value === null || value === "") return;
        next[filter.key] = value;
      });
      return next;
    });
    setPage(1);
  }, [searchFilterValues, searchFilters, searchKeyword]);

  const resetSearch = useCallback(() => {
    setKeyword("");
    setSearchKeyword("");
    setFilterValues({});
    setSearchFilterValues({});
    setSearchFilterEpoch((epoch) => epoch + 1);
    setPage(1);
  }, []);

  const allColumns = normalizeListColumns<ResourceRecord>(
    actions.length
      ? [
          ...columns,
          {
            title: t("common.actions"),
            key: "actions",
            width: actionColumnWidth(actions, showAllActions),
            render: (_, row) => (
              <TableActionGroup
                showAll={showAllActions}
                actions={actions
                  .filter((action) => !action.hidden?.(row))
                  .map((action) => ({
                    ...action,
                    confirmName: action.confirmName?.(row),
                    confirmTitle: action.confirmTitle?.(row),
                    onClick: () => action.onClick(row, load),
                  }))}
              />
            ),
          },
        ]
      : columns,
  );

  const filterNodes = searchFilters.map((filter) => {
    if (filter.type === "dateRange") {
      const [fromKey, toKey] = filter.rangeKeys || [
        `${filter.key}From`,
        `${filter.key}To`,
      ];
      const rangeValue = resolveSearchDateRangeValue({
        isStagedSearch: true,
        filterKey: filter.key,
        fromKey,
        toKey,
        filterValues,
        searchFilterValues,
      });
      return (
        <DatePicker.RangePicker
          allowClear
          inputReadOnly
          key={`${filter.key}-${searchFilterEpoch}`}
          placeholder={
            filter.placeholder
              ? [filter.placeholder, filter.placeholder]
              : [filter.label, filter.label]
          }
          separator={t("common.rangeSeparator")}
          style={{ width: filter.width || 260 }}
          value={rangeValue}
          onChange={(dates) => {
            setSearchFilterValues((previous) => ({
              ...previous,
              [filter.key]: dates,
            }));
          }}
        />
      );
    }
    if (filter.type === "select") {
      return (
        <Select
          allowClear
          aria-label={filter.label}
          key={`${filter.key}-${searchFilterEpoch}`}
          options={filter.options}
          optionRender={
            filter.optionRender
              ? (item) =>
                  filter.optionRender!(item.data as DataTableSelectOption)
              : undefined
          }
          placeholder={filter.placeholder || allFieldPlaceholder(filter.label)}
          style={{ width: filter.width || 160 }}
          value={searchFilterValues[filter.key] as
            | string
            | number
            | boolean
            | undefined}
          onChange={(value) => {
            setSearchFilterValues((previous) => ({
              ...previous,
              [filter.key]: value,
            }));
          }}
        />
      );
    }
    return (
      <Input
        allowClear
        key={`${filter.key}-${searchFilterEpoch}`}
        placeholder={filter.placeholder || filter.label}
        style={{ width: filter.width || 160 }}
        value={String(searchFilterValues[filter.key] ?? "")}
        onChange={(event) => {
          setSearchFilterValues((previous) => ({
            ...previous,
            [filter.key]: event.target.value,
          }));
        }}
        onPressEnter={() => applyStagedSearch()}
      />
    );
  });

  return (
    <Page title={title}>
      <Card className="table-card fit-list">
        <ListPagePanel
          title={listTitle ?? t("common.listTitle", { title })}
          toolbar={{
            search: (
              <Space wrap>
                {hideKeyword ? null : (
                  <Input
                    allowClear
                    placeholder={keywordPlaceholder || t("common.keyword")}
                    value={staged ? searchKeyword : keyword}
                    onChange={(event) => {
                      if (staged) setSearchKeyword(event.target.value);
                      else setKeyword(event.target.value);
                    }}
                    onPressEnter={() => {
                      if (staged) applyStagedSearch();
                      else void load();
                    }}
                  />
                )}
                {filterNodes}
                <Tooltip title={t("common.search")}>
                  <Button
                    aria-label={t("common.search")}
                    type="primary"
                    icon={<Search size={16} />}
                    onClick={() => {
                      if (staged) applyStagedSearch();
                      else void load();
                    }}
                  />
                </Tooltip>
                <Tooltip title={t("common.reset")}>
                  <Button
                    aria-label={t("common.reset")}
                    icon={<RotateCcw size={16} />}
                    onClick={resetSearch}
                  />
                </Tooltip>
              </Space>
            ),
            actions:
              selectable && selectionActions ? (
                <>
                  {selectionActions({
                    selectedKeys: selectedRowKeys,
                    clear: clearSelection,
                  })}
                  {extra}
                </>
              ) : (
                extra
              ),
          }}
        >
          <TablePanel
            className="list-page-table"
            bordered
            sticky
            scroll={{ x: "max-content" }}
            columns={allColumns}
            dataSource={items}
            loading={loading}
            rowKey={rowKey}
            // A disabled row is de-emphasised, never hidden — the list is where
            // a historical row is inspected and re-enabled.
            rowClassName={(record) => listRowClassName(record) ?? ""}
            rowSelection={
              selectable
                ? {
                    selectedRowKeys,
                    // Batch actions must never receive a disabled row: the box is
                    // off-limits and a stale key is dropped on change.
                    onChange: (keys) =>
                      setSelectedRowKeys(
                        (keys as number[]).filter((key) => {
                          const row = items.find((item) => Number(item.id) === Number(key));
                          return !row || !isDisabledRow(row);
                        }),
                      ),
                    getCheckboxProps: (row) =>
                      disabledRowCheckboxProps(row, t("common.disabledRowHint")) ?? {},
                  }
                : undefined
            }
            pagination={
              paged
                ? {
                    current: page,
                    pageSize,
                    total,
                    showSizeChanger: true,
                    showTotal: (n) => t("common.total", { count: n }),
                    onChange: (p, s) => {
                      setPage(p);
                      setPageSize(s);
                    },
                  }
                : false
            }
          />
        </ListPagePanel>
      </Card>
    </Page>
  );
}
