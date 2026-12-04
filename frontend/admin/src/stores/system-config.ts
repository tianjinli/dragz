import { create } from 'zustand';
import { listPublicConfigsApi, type ResourceRecord } from '@/api/system';

/** dayjs-compatible tokens: YYYY MM DD HH mm ss */
export const DEFAULT_DATE_TIME_FORMAT = 'YYYY-MM-DD HH:mm:ss';
export const DEFAULT_SCHEDULED_PURGE_DAYS = 30;
export const DEFAULT_INVITE_TTL_HOURS = 72;

function configKey(row: ResourceRecord) {
  return String(row.configKey ?? row.key ?? '');
}

function configValue(row: ResourceRecord) {
  return String(row.value ?? row.configValue ?? '');
}

interface SystemConfigState {
  loaded: boolean;
  values: Record<string, string>;
  refresh: () => Promise<void>;
  get: (key: string, fallback?: string) => string;
}

export const useSystemConfigStore = create<SystemConfigState>((set, get) => ({
  loaded: false,
  values: {},
  refresh: async () => {
    try {
      // /system/configs/public only needs a session, so users without
      // system:config:query still get date formats, copyright, etc.
      const rows = await listPublicConfigsApi();
      const values: Record<string, string> = {};
      for (const row of rows || []) {
        const key = configKey(row);
        if (key) values[key] = configValue(row);
      }
      set({ loaded: true, values });
    } catch {
      set({ loaded: true });
    }
  },
  get: (key, fallback = '') => {
    const value = get().values[key];
    if (value == null || value === '') return fallback;
    return value;
  },
}));

export function getDateTimeFormat() {
  const raw = useSystemConfigStore
    .getState()
    .get('system.dateTimeFormat', DEFAULT_DATE_TIME_FORMAT)
    .trim();
  return raw || DEFAULT_DATE_TIME_FORMAT;
}

export function getScheduledPurgeDays() {
  const raw = Number(useSystemConfigStore.getState().get('system.scheduledPurgeDays', String(DEFAULT_SCHEDULED_PURGE_DAYS)));
  return Number.isFinite(raw) && raw >= 1 && raw <= 3650
    ? Math.trunc(raw)
    : DEFAULT_SCHEDULED_PURGE_DAYS;
}

export function getInviteTtlHours() {
  const raw = Number(useSystemConfigStore.getState().get('security.inviteTtlHours', String(DEFAULT_INVITE_TTL_HOURS)));
  return Number.isFinite(raw) && raw >= 1 && raw <= 24 * 30
    ? Math.trunc(raw)
    : DEFAULT_INVITE_TTL_HOURS;
}

/** Deployment-wide footer identity from sys_config. */
export function getCopyrightInfo() {
  const config = useSystemConfigStore.getState();
  return {
    companyName: config.get('system.companyName'),
    companySiteLink: config.get('system.companySiteLink'),
    copyright: config.get('system.copyright'),
    icp: config.get('system.icp'),
    icpLink: config.get('system.icpLink'),
  };
}
