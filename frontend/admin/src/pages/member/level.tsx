import { useTranslation } from 'react-i18next';
import { Check, Star } from 'lucide-react';
import { apiPut } from '@/api/request';
import { ResourceCrudPage, isEnabled } from '@/components/ResourceCrudPage';
import { Page } from '@/components/Page';

/** Member level definitions (plugins/member). */
export function MemberLevelPage() {
  const { t } = useTranslation();
  return (
    <Page title={t('pages.member_level.title')}>
      <ResourceCrudPage
        title={t('pages.member_level.title')}
        endpoint="/member/levels"
        searchMode="none"
        createCode="member:level:create"
        updateCode="member:level:update"
        deleteCode="member:level:delete"
        defaultValues={{
          minGrowth: 0,
          discountRate: '100.00',
          pointsRate: '1.00',
          isDefault: false,
          enabled: true,
        }}
        columns={[
          { title: t('pages.member_level.name'), dataIndex: 'name', width: 160 },
          { title: t('pages.member_level.code'), dataIndex: 'code', width: 140 },
          { title: t('pages.member_level.minGrowth'), dataIndex: 'minGrowth', width: 130 },
          { title: t('pages.member_level.discountRate'), dataIndex: 'discountRate', width: 130 },
          { title: t('pages.member_level.pointsRate'), dataIndex: 'pointsRate', width: 130 },
          {
            title: t('pages.member_level.isDefault'),
            dataIndex: 'isDefault',
            width: 100,
            align: 'center',
            render: (value) =>
              value === true ? (
                <span
                  aria-label={t('pages.member_level.isDefault')}
                  className="default-mark"
                  role="img"
                >
                  <Check size={16} />
                </span>
              ) : null,
          },
          { title: t('common.status'), dataIndex: 'enabled', width: 100, align: 'center' },
          { title: t('common.remark'), dataIndex: 'remark', width: 220 },
        ]}
        fields={[
          { key: 'name', label: t('pages.member_level.name'), required: true },
          { key: 'code', label: t('pages.member_level.code'), required: true },
          { key: 'minGrowth', label: t('pages.member_level.minGrowth'), type: 'number', required: true },
          { key: 'discountRate', label: t('pages.member_level.discountRate'), required: true },
          { key: 'pointsRate', label: t('pages.member_level.pointsRate'), required: true },
          {
            key: 'isDefault',
            label: t('pages.member_level.isDefault'),
            type: 'switch',
            listOnly: true,
          },
          { key: 'enabled', label: t('common.enabled'), type: 'switch', listOnly: true },
          { key: 'remark', label: t('common.remark'), type: 'textarea' },
        ]}
        rowActions={[
          {
            icon: <Star size={16} />,
            label: t('pages.member_level.setDefault'),
            hidden: (row) => row.isDefault === true,
            disabled: (row) => !isEnabled(row.enabled),
            onClick: async (row) => {
              try {
                await apiPut(`/member/levels/${row.id}/default`);
              } catch {
                // The request layer already surfaced the error. Resolve so the
                // table reloads and drops a row that no longer exists (for
                // example after the plugin was uninstalled and reinstalled).
              }
            },
          },
        ]}
      />
    </Page>
  );
}
