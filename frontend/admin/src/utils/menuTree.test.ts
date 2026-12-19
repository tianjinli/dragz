import { describe, expect, it } from 'vitest';
import { reparentOrphanRows } from '@/components/ResourceCrudPage';
import { buildMenuTree } from './menuTree';

describe('buildMenuTree with repaired picker rows', () => {
  it('keeps a disabled ancestor that is needed by an enabled child', () => {
    const rows = [
      { id: 1, parentId: 0, name: 'parent' },
      { id: 2, parentId: 1, name: 'child' },
    ];
    const tree = buildMenuTree(rows, { title: (item) => item.name });
    expect(tree).toHaveLength(1);
    expect(tree[0].children?.map((node) => node.key)).toEqual([2]);
  });

  it('promotes an orphan to the root when its parent was filtered out', () => {
    const rows = reparentOrphanRows([{ id: 2, parentId: 1, name: 'child' }]);
    const tree = buildMenuTree(rows, { title: (item) => item.name });
    expect(tree.map((node) => node.key)).toEqual([2]);
  });

  it('does not loop on a dirty parent cycle', () => {
    const rows = reparentOrphanRows([
      { id: 1, parentId: 2, name: 'a' },
      { id: 2, parentId: 1, name: 'b' },
    ]);
    const tree = buildMenuTree(rows, { title: (item) => item.name });
    expect(tree.map((node) => node.key)).toEqual([1, 2]);
  });
});
