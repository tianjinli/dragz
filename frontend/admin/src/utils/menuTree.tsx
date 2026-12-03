import type { ReactNode } from "react";

/** Minimal shape the tree builder needs: any record with a numeric id. */
export interface MenuTreeRecord {
  id: number;
}

export interface MenuTreeNode {
  key: number;
  title: ReactNode;
  disabled?: boolean;
  disableCheckbox?: boolean;
  children?: MenuTreeNode[];
}

export interface MenuTreeOptions<T extends MenuTreeRecord> {
  /** Which parent level to expand; the root call uses 0. */
  parentId?: number;
  title?: (item: T) => ReactNode;
  disabled?: (item: T) => boolean;
  disableCheckbox?: (item: T) => boolean;
  /** Reads the parent id off a record; defaults to `parentId`. */
  parentOf?: (item: T) => number;
}

function defaultParentOf(item: MenuTreeRecord): number {
  const parentId = (item as { parentId?: number | null }).parentId;
  return Number(parentId || 0);
}

// buildMenuTree turns the flat /system/menus response into antd tree nodes.
// Callers own the title (icon, button tag, translation) and the disabled rule;
// the shape is shared by the role editor and the plan menu picker.
export function buildMenuTree<T extends MenuTreeRecord>(
  items: T[],
  options: MenuTreeOptions<T> = {},
): MenuTreeNode[] {
  const {
    parentId = 0,
    title,
    disabled,
    disableCheckbox,
    parentOf = defaultParentOf,
  } = options;
  return items
    .filter((item) => parentOf(item) === parentId)
    .map((item) => {
      const children = buildMenuTree(items, { ...options, parentId: item.id });
      return {
        key: item.id,
        title: title ? title(item) : String((item as { name?: unknown }).name ?? ""),
        ...(disabled && disabled(item) ? { disabled: true } : {}),
        ...(disableCheckbox && disableCheckbox(item)
          ? { disableCheckbox: true }
          : {}),
        ...(children.length ? { children } : {}),
      };
    });
}

// menuTreeNumericKeys collects every node key, used to check a whole tree.
export function menuTreeNumericKeys(nodes: MenuTreeNode[]): number[] {
  return nodes.flatMap((node) => [
    node.key,
    ...(node.children ? menuTreeNumericKeys(node.children) : []),
  ]);
}

export function menuTreeExpandableKeys(nodes: MenuTreeNode[]): number[] {
  return nodes.flatMap((node) => [
    ...(node.children?.length ? [node.key] : []),
    ...(node.children ? menuTreeExpandableKeys(node.children) : []),
  ]);
}
