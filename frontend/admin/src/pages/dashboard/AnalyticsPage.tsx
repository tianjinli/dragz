import { useEffect, useMemo, useState, type ReactNode } from 'react';
import {
  Card,
  Col,
  Empty,
  Row,
  Segmented,
  Skeleton,
  Statistic,
  Tooltip,
  Typography,
  theme as antdTheme,
} from 'antd';
import dayjs from 'dayjs';
import { Clock, FolderTree, Globe, HardDrive, LogIn, Users } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
  getDashboardApi,
  listLoginLogsApi,
  type DashboardAccessCount,
  type DashboardSummary,
} from '@/api/system';
import { Page } from '@/components/Page';
import { UserAvatar } from '@/components/UserAvatar';
import { flattenMenus } from '@/router/menu-utils';
import { useAccessStore } from '@/stores/access';
import { formatFileSize } from '@/utils/format-file-size';

function num(value: unknown): number {
  const parsed = Number(value ?? 0);
  return Number.isFinite(parsed) ? parsed : 0;
}

interface LoginRecord {
  id?: number | string;
  username?: string;
  displayName?: string;
  ip?: string;
  createdAt?: string;
}

const PALETTE = ['#5b8ff9', '#5ad8a6', '#f6bd16', '#e8684a', '#9270ca', '#6dc8ec'];

/** Device buckets come from the user agent: desktop → PC, phone → iPhone/Android. */
const DEVICE_LABELS: Record<string, string> = {
  pc: 'devicePc',
  iphone: 'deviceIphone',
  android: 'deviceAndroid',
  other: 'deviceOther',
  // Older backends grouped by operating system instead of device.
  windows: 'devicePc',
  osx: 'devicePc',
  linux: 'devicePc',
  desktop: 'devicePc',
  ios: 'deviceIphone',
};
const BROWSER_LABELS: Record<string, string> = {
  chrome: 'browserChrome',
  edge: 'browserEdge',
  quark: 'browserQuark',
  safari: 'browserSafari',
  firefox: 'browserFirefox',
  opera: 'browserOpera',
  other: 'terminalOther',
};

const formatCount = (value: unknown) => num(value).toLocaleString();

/**
 * Monotone cubic interpolation → cubic bezier segments. At regular points the
 * tangent is the arithmetic mean of the two neighbouring chords, so the arcs
 * on both sides of a data point are symmetric (the harmonic mean biased the
 * tangent toward the flatter side and produced lopsided shoulders). Local
 * extrema keep a horizontal tangent, which prevents the curve from ever
 * overshooting the axis without clamping (clamping caused the straight kinks).
 */
function smoothPath(points: Array<{ x: number; y: number }>) {
  const round = (value: number) => Math.round(value * 100) / 100;
  if (points.length < 2) {
    return points.length ? `M${round(points[0].x)},${round(points[0].y)}` : '';
  }
  const dx: number[] = [];
  const slope: number[] = [];
  for (let index = 0; index < points.length - 1; index += 1) {
    dx[index] = points[index + 1].x - points[index].x;
    slope[index] = dx[index] === 0 ? 0 : (points[index + 1].y - points[index].y) / dx[index];
  }
  const tangent: number[] = Array.from({ length: points.length }, () => 0);
  tangent[0] = slope[0];
  tangent[points.length - 1] = slope[slope.length - 1];
  for (let index = 1; index < points.length - 1; index += 1) {
    // A local extremum must have a horizontal tangent, otherwise the cubic
    // would overshoot the neighbouring data point.
    if (slope[index - 1] * slope[index] <= 0) {
      tangent[index] = 0;
    } else {
      // Arithmetic mean keeps both sides symmetric; the 3·min bound is the
      // Fritsch–Carlson monotonicity limit, which only bites on extreme flat
      // → steep transitions and stops the curve bulging past the axis there.
      const mean = (slope[index - 1] + slope[index]) / 2;
      const limit = 3 * Math.min(Math.abs(slope[index - 1]), Math.abs(slope[index]));
      tangent[index] = Math.sign(mean) * Math.min(Math.abs(mean), limit);
    }
  }
  let d = `M${round(points[0].x)},${round(points[0].y)}`;
  for (let index = 0; index < points.length - 1; index += 1) {
    const h = dx[index] / 3;
    const c1x = points[index].x + h;
    const c1y = points[index].y + tangent[index] * h;
    const c2x = points[index + 1].x - h;
    const c2y = points[index + 1].y - tangent[index + 1] * h;
    d += `C${round(c1x)},${round(c1y)} ${round(c2x)},${round(c2y)} ${round(points[index + 1].x)},${round(points[index + 1].y)}`;
  }
  return d;
}

/** The stat icon links to its menu only when that menu is visible to the user. */
function StatIcon({
  component,
  color,
  children,
}: {
  component: string;
  color: string;
  children: ReactNode;
}) {
  const menus = useAccessStore((state) => state.menus);
  const navigate = useNavigate();
  const target = useMemo(
    () => flattenMenus(menus).find((menu) => menu.component === component)?.path,
    [menus, component],
  );
  return (
    <div
      className="stat-icon"
      role={target ? 'button' : undefined}
      tabIndex={target ? 0 : undefined}
      onClick={target ? () => navigate(target) : undefined}
      onKeyDown={target ? (event) => {
        if (event.key === 'Enter' || event.key === ' ') navigate(target);
      } : undefined}
      style={{ background: `${color}1c`, color }}
    >
      {children}
    </div>
  );
}

/** Tooltip body for one trend point: date on top, one row per series. */
function TrendTip({ date, visits, unique, color, uniqueColor, t }: {
  date: string;
  visits: number;
  unique: number;
  color: string;
  uniqueColor: string;
  t: (key: string) => string;
}) {
  return (
    <div className="dashboard-tip">
      <div className="dashboard-tip-title">{date}</div>
      <div className="dashboard-tip-row">
        <i style={{ background: color }} />
        <span>{t('pages.dashboard.visits')}</span>
        <b>{formatCount(visits)}</b>
      </div>
      <div className="dashboard-tip-row">
        <i style={{ background: uniqueColor }} />
        <span>{t('pages.dashboard.uniqueIp')}</span>
        <b>{formatCount(unique)}</b>
      </div>
    </div>
  );
}

/** Tooltip body for one two-hour bucket. */
function HourTip({ label, count, color, t }: {
  label: string;
  count: number;
  color: string;
  t: (key: string) => string;
}) {
  return (
    <div className="dashboard-hour-tip">
      <i style={{ background: color }} />
      <div>
        <div className="dashboard-hour-tip-title">{label}:00</div>
        <div className="dashboard-hour-tip-value">
          <span>{t('pages.dashboard.visits')}</span>
          <b>{formatCount(count)}</b>
        </div>
      </div>
    </div>
  );
}

/** Two-series smoothed area chart with a hovered day marker and tooltip. */
function TrendChart({ items, color, uniqueColor, t }: {
  items: DashboardAccessCount[];
  color: string;
  uniqueColor: string;
  t: (key: string) => string;
}) {
  const [hover, setHover] = useState<number | null>(null);
  if (!items.length) return <div className="dashboard-empty">—</div>;
  const width = 820;
  const height = 220;
  const padX = 8;
  const padTop = 12;
  const padBottom = 26;
  const plotHeight = height - padTop - padBottom;
  const baseY = padTop + plotHeight;
  const max = Math.max(1, ...items.map((item) => num(item.count)), ...items.map((item) => num(item.unique)));
  const step = items.length > 1 ? (width - padX * 2) / (items.length - 1) : 0;
  const pointX = (index: number) => padX + index * step;
  const pointY = (value: number) => padTop + plotHeight - (num(value) / max) * plotHeight;
  const visitsPoints = items.map((item, index) => ({ x: pointX(index), y: pointY(item.count) }));
  const uniquePoints = items.map((item, index) => ({ x: pointX(index), y: pointY(item.unique) }));
  const visitsLine = smoothPath(visitsPoints);
  const uniqueLine = smoothPath(uniquePoints);
  const visitsArea = `${visitsLine} L${width - padX},${baseY} L${padX},${baseY} Z`;
  const labelStep = Math.max(1, Math.ceil(items.length / 8));
  // The generated series always ends today, so the full date is derived backwards.
  const dateOf = (index: number) => dayjs().subtract(items.length - 1 - index, 'day').format('YYYY-MM-DD');
  const active = hover === null ? null : items[hover];
  return (
    <div className="dashboard-trend-chart">
      <svg className="dashboard-line-chart" viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" role="img">
        {[0, 1, 2, 3].map((index) => (
          <line
            key={index}
            x1={padX}
            x2={width - padX}
            y1={padTop + (plotHeight / 3) * index}
            y2={padTop + (plotHeight / 3) * index}
            stroke="var(--border)"
            strokeWidth="1"
            strokeDasharray="3 3"
          />
        ))}
        <path d={visitsArea} fill={color} opacity="0.1" />
        <path d={visitsLine} fill="none" stroke={color} strokeWidth="2" vectorEffect="non-scaling-stroke" />
        <path d={uniqueLine} fill="none" stroke={uniqueColor} strokeWidth="2" vectorEffect="non-scaling-stroke" />
        {hover !== null && (
          <line
            x1={pointX(hover)}
            x2={pointX(hover)}
            y1={padTop}
            y2={baseY}
            stroke="var(--muted)"
            strokeWidth="1"
            strokeDasharray="3 3"
            vectorEffect="non-scaling-stroke"
          />
        )}
        {items.map((item, index) => index % labelStep === 0 || index === items.length - 1 ? (
          <text key={item.label} x={pointX(index)} y={height - 6} textAnchor="middle" className="dashboard-chart-label">
            {item.label}
          </text>
        ) : null)}
      </svg>
      {hover !== null && active && (
        <>
          <span
            className="dashboard-trend-dot"
            style={{
              left: `${(pointX(hover) / width) * 100}%`,
              top: `${(pointY(active.count) / height) * 100}%`,
              borderColor: color,
            }}
          />
          <span
            className="dashboard-trend-dot"
            style={{
              left: `${(pointX(hover) / width) * 100}%`,
              top: `${(pointY(active.unique) / height) * 100}%`,
              borderColor: uniqueColor,
            }}
          />
        </>
      )}
      <div className="dashboard-trend-hits" onMouseLeave={() => setHover(null)}>
        {items.map((item, index) => (
          <Tooltip
            key={`${item.label}-${index}`}
            mouseEnterDelay={0}
            placement="top"
            title={(
              <TrendTip
                color={color}
                date={dateOf(index)}
                t={t}
                unique={num(item.unique)}
                uniqueColor={uniqueColor}
                visits={num(item.count)}
              />
            )}
          >
            <span
              className="dashboard-trend-hit"
              style={{ left: `${(index / items.length) * 100}%`, width: `${100 / items.length}%` }}
              onMouseEnter={() => setHover(index)}
            />
          </Tooltip>
        ))}
      </div>
    </div>
  );
}

/** Vertical bars for the two-hour access buckets. */
function HourChart({ items, color, t }: {
  items: DashboardAccessCount[];
  color: string;
  t: (key: string) => string;
}) {
  if (!items.length) return <div className="dashboard-empty">—</div>;
  const max = Math.max(1, ...items.map((item) => num(item.count)));
  return (
    <div className="dashboard-hour-chart">
      <div className="dashboard-hour-bars">
        {items.map((item) => (
          <div className="dashboard-hour-col" key={item.label}>
            <Tooltip
              mouseEnterDelay={0}
              placement="top"
              title={<HourTip color={color} count={num(item.count)} label={item.label} t={t} />}
            >
              <div
                className="dashboard-hour-bar"
                style={{ height: `${Math.max(2, (num(item.count) / max) * 100)}%`, background: color }}
              />
            </Tooltip>
          </div>
        ))}
      </div>
      <div className="dashboard-hour-labels">
        {items.map((item, index) => (
          <span key={item.label}>{index % 2 === 0 ? `${item.label}:00` : ''}</span>
        ))}
      </div>
    </div>
  );
}

/** Donut chart with a legend below it. */
function DonutChart({ items, nameOf, emptyLabel }: {
  items: DashboardAccessCount[];
  nameOf: (label: string) => string;
  emptyLabel?: string;
}) {
  const total = items.reduce((sum, item) => sum + num(item.count), 0);
  const radius = 62;
  const circumference = 2 * Math.PI * radius;
  let offset = 0;
  return (
    <div className="dashboard-donut-wrap">
      <svg className="dashboard-donut" viewBox="0 0 180 180" role="img">
        <circle cx="90" cy="90" r={radius} fill="none" stroke="var(--surface-soft)" strokeWidth="26" />
        {total > 0 && items.map((item, index) => {
          const fraction = num(item.count) / total;
          const length = fraction * circumference;
          const dashOffset = -offset;
          offset += length;
          return (
            <circle
              key={item.label}
              cx="90"
              cy="90"
              r={radius}
              fill="none"
              stroke={PALETTE[index % PALETTE.length]}
              strokeWidth="26"
              strokeDasharray={`${length} ${circumference - length}`}
              strokeDashoffset={dashOffset}
              transform="rotate(-90 90 90)"
            >
              <title>{`${nameOf(item.label)} ${Math.round(fraction * 100)}%`}</title>
            </circle>
          );
        })}
        <text x="90" y="86" textAnchor="middle" className="dashboard-donut-total">{total}</text>
        <text x="90" y="104" textAnchor="middle" className="dashboard-donut-caption">TOTAL</text>
      </svg>
      <div className="dashboard-donut-legend">
        {items.length ? items.map((item, index) => (
          <span key={item.label}>
            <i style={{ background: PALETTE[index % PALETTE.length] }} />
            {nameOf(item.label)}
          </span>
        )) : (
          <span className="dashboard-donut-empty">{emptyLabel ?? "—"}</span>
        )}
      </div>
    </div>
  );
}

/** Compact recent-login list, one row per account. */
function RecentUsers({ logins }: { logins: LoginRecord[] }) {
  const { t } = useTranslation();
  if (!logins.length) {
    return (
      <div className="dashboard-recent-empty">
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={t('pages.dashboard.noData')} />
      </div>
    );
  }
  return (
    <div className="dashboard-recent-users">
      {logins.map((row, index) => (
        <div className="dashboard-recent-row" key={String(row.id ?? `${row.username}-${row.createdAt}`)}>
          <span className="dashboard-recent-name" title={row.displayName || row.username}>
            {row.displayName || row.username || '—'}
          </span>
          <span className="dashboard-recent-ip">{row.ip || '—'}</span>
          <span className="dashboard-recent-time">
            {row.createdAt ? dayjs(row.createdAt).format('MM-DD HH:mm') : '—'}
          </span>
          <span className="dashboard-recent-index">{index + 1}</span>
        </div>
      ))}
    </div>
  );
}

export function AnalyticsPage() {
  const { t } = useTranslation();
  const { token } = antdTheme.useToken();
  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<DashboardSummary | null>(null);
  const [access, setAccess] = useState<{
    trend: DashboardAccessCount[];
    hours: DashboardAccessCount[];
    terminals: DashboardAccessCount[];
    browsers: DashboardAccessCount[];
  }>({ trend: [], hours: [], terminals: [], browsers: [] });
  const [logins, setLogins] = useState<LoginRecord[]>([]);
  const [trendDays, setTrendDays] = useState<'7' | '30'>('7');
  const user = useAccessStore((state) => state.userInfo);

  useEffect(() => {
    let cancelled = false;
    void getDashboardApi()
      .then((value) => {
        if (cancelled) return;
        setData(value.summary ?? null);
        setAccess(value.access ?? { trend: [], hours: [], terminals: [], browsers: [] });
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    void listLoginLogsApi({ page: 1, pageSize: 30 })
      .then((value) => {
        if (cancelled) return;
        const rows = Array.isArray(value.items) ? (value.items as LoginRecord[]) : [];
        // One row per account: the list is newest-first, so the first hit wins.
        const seen = new Set<string>();
        const unique = rows.filter((row) => {
          const key = String(row.username ?? row.displayName ?? row.id ?? '').toLowerCase();
          if (!key || seen.has(key)) return false;
          seen.add(key);
          return true;
        });
        setLogins(unique.slice(0, 8));
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  const displayName = user?.realName || user?.username || t('pages.dashboard.greetingFallback');
  const greeting = useMemo(() => {
    const hour = dayjs().hour();
    const key = hour < 12 ? 'greetingMorning' : hour < 18 ? 'greetingAfternoon' : 'greetingEvening';
    return t(`pages.dashboard.${key}`, { name: displayName });
  }, [t, displayName]);

  const lastLogin = logins.find((row) => row.username === user?.username) ?? logins[0];
  const lastLoginIp = lastLogin?.ip || '—';
  const lastLoginAt = lastLogin?.createdAt
    ? dayjs(lastLogin.createdAt).format('YYYY-MM-DD HH:mm:ss')
    : '—';

  const stats = useMemo(() => [
    {
      icon: <Users size={20} />,
      component: '/system/member/index',
      label: t('pages.dashboard.userCount'),
      value: num(data?.users),
      color: token.colorPrimary,
    },
    {
      icon: <FolderTree size={20} />,
      component: '/system/security/online-user',
      label: t('pages.dashboard.onlineSessions'),
      value: num(data?.onlineSessions),
      color: token.colorSuccess,
    },
    {
      icon: <LogIn size={20} />,
      component: '/system/log/login',
      label: t('pages.dashboard.todayLogins'),
      value: num(data?.todayLogins),
      color: token.colorWarning,
    },
    {
      icon: <HardDrive size={20} />,
      component: '/system/file/index',
      label: t('pages.dashboard.storageUsage'),
      value: formatFileSize(data?.storageBytes),
      color: token.colorInfo,
    },
  ], [data, t, token]);

  const trendItems = useMemo(
    () => (trendDays === '7' ? access.trend.slice(-7) : access.trend),
    [access.trend, trendDays],
  );

  // Fill the 12 two-hour buckets so the chart has a stable shape.
  const hours = useMemo(() => {
    const counts = new Map(access.hours.map((item) => [item.label, num(item.count)]));
    return Array.from({ length: 12 }, (_, index) => {
      const label = String(index * 2).padStart(2, '0');
      return { label, count: counts.get(label) ?? 0, unique: 0 };
    });
  }, [access.hours]);

  const deviceLabel = (label: string) => t(`pages.dashboard.${DEVICE_LABELS[label] ?? 'deviceOther'}`);
  const browserLabel = (label: string) => t(`pages.dashboard.${BROWSER_LABELS[label] ?? 'terminalOther'}`);

  return (
    <Page>
      <Skeleton loading={loading} active paragraph={{ rows: 10 }}>
        <div className="dashboard-stack">
          <Card className="dashboard-hero">
            <div className="dashboard-hero-main">
              <div className="dashboard-hero-avatar">
                <UserAvatar name={displayName} size={52} src={user?.avatar} />
              </div>
              <div className="dashboard-hero-body">
                <Typography.Title level={4} className="dashboard-hero-title">
                  {greeting}
                </Typography.Title>
                <div className="dashboard-hero-meta">
                  <span>
                    <Globe size={13} className="dashboard-hero-meta-icon" aria-hidden />
                    {lastLoginIp}
                  </span>
                  <span>
                    <Clock size={13} className="dashboard-hero-meta-icon" aria-hidden />
                    {lastLoginAt}
                  </span>
                </div>
              </div>
            </div>
          </Card>

          <Row gutter={[10, 10]}>
            {stats.map((item) => (
              <Col xs={24} sm={12} xl={6} key={item.label}>
                <Card className="stat-card">
                  <StatIcon component={item.component} color={item.color}>{item.icon}</StatIcon>
                  <Statistic title={item.label} value={item.value} />
                </Card>
              </Col>
            ))}
          </Row>

          <Row gutter={[10, 10]}>
            <Col xs={24} xl={16}>
              <Card
                className="dashboard-chart-card"
                title={t('pages.dashboard.accessTrend')}
                extra={
                  <Segmented
                    className="dashboard-trend-segmented"
                    size="small"
                    value={trendDays}
                    onChange={(value) => setTrendDays(value as '7' | '30')}
                    options={[
                      { label: t('pages.dashboard.last7Days'), value: '7' },
                      { label: t('pages.dashboard.last30Days'), value: '30' },
                    ]}
                  />
                }
              >
                <div className="dashboard-card-desc">{t('pages.dashboard.accessTrendDesc')}</div>
                <div className="dashboard-trend-legend">
                  <span><i style={{ background: PALETTE[0] }} />{t('pages.dashboard.uniqueIp')}</span>
                  <span><i style={{ background: '#8fb8ff' }} />{t('pages.dashboard.visits')}</span>
                </div>
                <TrendChart items={trendItems} color="#8fb8ff" uniqueColor={PALETTE[0]} t={t} />
              </Card>
            </Col>
            <Col xs={24} xl={8}>
              <Card className="dashboard-chart-card" title={t('pages.dashboard.accessHours')}>
                <div className="dashboard-card-desc">{t('pages.dashboard.accessHoursDesc')}</div>
                <HourChart items={hours} color={PALETTE[0]} t={t} />
              </Card>
            </Col>
          </Row>

          <Row className="dashboard-equal-row" gutter={[10, 10]}>
            <Col xs={24} xl={8}>
              <Card className="dashboard-chart-card" title={t('pages.dashboard.recentUsers')}>
                <RecentUsers logins={logins} />
              </Card>
            </Col>
            <Col xs={24} xl={8}>
              <Card className="dashboard-chart-card" title={t('pages.dashboard.terminals')}>
                <div className="dashboard-card-desc">{t('pages.dashboard.terminalsDesc')}</div>
                <DonutChart
                  emptyLabel={t('pages.dashboard.noData')}
                  items={access.terminals}
                  nameOf={deviceLabel}
                />
              </Card>
            </Col>
            <Col xs={24} xl={8}>
              <Card className="dashboard-chart-card" title={t('pages.dashboard.browsers')}>
                <div className="dashboard-card-desc">{t('pages.dashboard.browsersDesc')}</div>
                <DonutChart
                  emptyLabel={t('pages.dashboard.noData')}
                  items={access.browsers}
                  nameOf={browserLabel}
                />
              </Card>
            </Col>
          </Row>
        </div>
      </Skeleton>
    </Page>
  );
}
