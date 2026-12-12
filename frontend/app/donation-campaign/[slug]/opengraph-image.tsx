import { ImageResponse } from 'next/og';
import QRCode from 'qrcode';
import type { ReactNode } from 'react';

import { APP_CONFIG } from '@/configs/app.config';
import {
  DonationCampaign,
  DonationCampaignService,
  ECampaignStatus,
  getCampaignStatusLabel,
  truncateWalletAddress,
} from '@/modules/donation-campaign';
import { NumberUtil } from '@/utils';

export const alt = 'Campaign Preview';
export const size = { width: 1200, height: 630 };
export const contentType = 'image/png';
export const runtime = 'edge';
export const revalidate = 300;

const COLORS = {
  background: '#0B1533',
  primary: '#6941C6',
  primaryLight: '#A78BFA',
  text: '#FFFFFF',
  textMuted: '#94A3B8',
  textSubtle: '#64748B',
  card: '#FFFFFF',
  cardText: '#0B1533',
} as const;

const STATUS_COLORS: Record<ECampaignStatus, string> = {
  [ECampaignStatus.Active]: '#34D399',
  [ECampaignStatus.Draft]: '#FBBF24',
  [ECampaignStatus.Closed]: '#94A3B8',
};

const QR_SIZE = 256;

type OgFont = { name: string; data: ArrayBuffer; weight: 400 | 700; style: 'normal' };

const loadFont = (url: URL) =>
  fetch(url)
    .then((res) => res.arrayBuffer())
    .catch((e) => {
      console.error('OG font load error:', e);
      return null;
    });

const formatDate = (date: string) => {
  const parsed = new Date(date);
  if (!date || Number.isNaN(parsed.getTime())) return '';
  return parsed.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' });
};

// Longer names get a smaller size so up to three lines fit above the stats band
const getTitleSize = (title: string) => {
  if (title.length <= 28) return 72;
  if (title.length <= 56) return 58;
  return 48;
};

function Pill({ color, background, children }: { color: string; background: string; children: ReactNode }) {
  return (
    <div
      style={{
        display: 'flex',
        alignItems: 'center',
        marginLeft: 14,
        padding: '6px 14px',
        borderRadius: 999,
        backgroundColor: background,
        color,
        fontSize: 16,
        fontWeight: 700,
      }}
    >
      {children}
    </div>
  );
}

function Stat({ label, value, unit, large }: { label: string; value: string; unit?: string; large?: boolean }) {
  return (
    <div style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', marginRight: 56 }}>
      <span style={{ fontSize: 15, fontWeight: 700, letterSpacing: 2.5, color: COLORS.textSubtle }}>{label}</span>
      <div style={{ display: 'flex', alignItems: 'baseline', marginTop: 8 }}>
        <span style={{ fontSize: large ? 56 : 36, fontWeight: 700, lineHeight: 1, letterSpacing: large ? -1.5 : -0.5 }}>
          {value}
        </span>
        {unit && <span style={{ marginLeft: 10, fontSize: large ? 22 : 18, color: COLORS.textMuted }}>{unit}</span>}
      </div>
    </div>
  );
}

export default async function Image({ params }: { params: Promise<{ slug: string }> }) {
  try {
    const [fontRegular, fontBold] = await Promise.all([
      loadFont(new URL('../../../assets/font/Inter-Regular.ttf', import.meta.url)),
      loadFont(new URL('../../../assets/font/Inter-Bold.ttf', import.meta.url)),
    ]);

    const { slug } = await params;
    const isNumericId = /^\d+$/.test(slug);

    let campaign: DonationCampaign | null = null;
    try {
      campaign = isNumericId
        ? await DonationCampaignService.getCampaignById(slug)
        : await DonationCampaignService.getCampaignBySlug(slug);
    } catch (e) {
      console.error('OG DB Error:', e);
    }

    const name = campaign?.name || `Campaign ${slug}`;
    const goal = campaign?.goal;
    const raised = campaign?.total_amount ?? 0;
    const supporters = campaign?.total_contributors ?? 0;
    const walletAddress = campaign?.donation_wallet ?? '';
    const status = campaign?.status;
    const isClosed = status === ECampaignStatus.Closed;

    // goal is optional: the backend omits it or sends 0 when the campaign has no target
    const hasGoal = typeof goal === 'number' && goal > 0;
    const percentage = hasGoal ? (NumberUtil.scaleDown(raised) / goal) * 100 : 0;
    const percentLabel = percentage > 0 && percentage < 1 ? '<1%' : `${Math.round(percentage)}%`;
    const progressWidth = percentage > 0 ? Math.min(100, Math.max(2, percentage)) : 0;

    const endDateLabel = formatDate(campaign?.end_date ?? '');
    const hasEnded = !!endDateLabel && new Date(campaign?.end_date ?? '').getTime() < Date.now();

    // Same payload as the QR on the campaign page (donation-sidebar.tsx); generated locally so the
    // payment address never depends on a third-party image service
    let qrSrc = '';
    if (walletAddress && !isClosed) {
      try {
        const svg = await QRCode.toString(JSON.stringify({ type: 'transfer_wallet', wallet_address: walletAddress }), {
          type: 'svg',
          errorCorrectionLevel: 'M',
          margin: 1,
          color: { dark: COLORS.cardText, light: COLORS.card },
        });
        qrSrc = `data:image/svg+xml;base64,${btoa(svg)}`;
      } catch (e) {
        console.error('OG QR error:', e);
      }
    }
    const showQr = !!qrSrc;

    const fonts: OgFont[] = [];
    if (fontRegular) fonts.push({ name: 'Inter', data: fontRegular, weight: 400, style: 'normal' });
    if (fontBold) fonts.push({ name: 'Inter', data: fontBold, weight: 700, style: 'normal' });

    return new ImageResponse(
      <div
        style={{
          display: 'flex',
          flexDirection: 'column',
          width: '100%',
          height: '100%',
          backgroundColor: COLORS.background,
          // Satori ignores radial-gradient positions, so the corner glows are linear
          backgroundImage: 'linear-gradient(135deg, #25155F 0%, #0B1533 45%, #0B1533 70%, #1A1550 100%)',
          color: COLORS.text,
          fontFamily: 'Inter',
        }}
      >
        {/* Hero: campaign identity + QR */}
        <div style={{ display: 'flex', flex: 1, minHeight: 0, padding: '52px 64px 36px' }}>
          <div
            style={{ display: 'flex', flexDirection: 'column', flex: 1, minWidth: 0, paddingRight: showQr ? 48 : 0 }}
          >
            <div style={{ display: 'flex', alignItems: 'center' }}>
              <span style={{ fontSize: 18, fontWeight: 700, letterSpacing: 3, color: COLORS.primaryLight }}>
                MEZON DONG
              </span>
              {status !== undefined && (
                <Pill color={COLORS.text} background="rgba(255, 255, 255, 0.08)">
                  <div
                    style={{
                      width: 8,
                      height: 8,
                      marginRight: 8,
                      borderRadius: 999,
                      backgroundColor: STATUS_COLORS[status] ?? COLORS.textMuted,
                    }}
                  />
                  {getCampaignStatusLabel(status)}
                </Pill>
              )}
              {campaign?.verified && (
                <Pill color={COLORS.primaryLight} background="rgba(139, 92, 246, 0.16)">
                  <svg
                    width="16"
                    height="16"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke={COLORS.primaryLight}
                    strokeWidth="3"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    style={{ marginRight: 6 }}
                  >
                    <path d="M20 6 9 17l-5-5" />
                  </svg>
                  Verified
                </Pill>
              )}
            </div>

            <div
              style={{
                display: 'block',
                marginTop: 28,
                fontSize: getTitleSize(name),
                fontWeight: 700,
                lineHeight: 1.1,
                letterSpacing: -1.5,
                lineClamp: 3,
              }}
            >
              {name}
            </div>

            {endDateLabel && (
              <div style={{ display: 'flex', marginTop: 16, fontSize: 22, color: COLORS.textMuted }}>
                {`${hasEnded ? 'Ended' : 'Ends'} ${endDateLabel}`}
              </div>
            )}

            {!campaign && (
              <div style={{ display: 'flex', marginTop: 'auto', fontSize: 22, color: COLORS.textMuted }}>
                Open the link to view this campaign
              </div>
            )}
          </div>

          {showQr && (
            <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center' }}>
              <div
                style={{
                  display: 'flex',
                  padding: 16,
                  borderRadius: 24,
                  backgroundColor: COLORS.card,
                  boxShadow: '0 16px 48px rgba(105, 65, 198, 0.45)',
                }}
              >
                <img src={qrSrc} width={QR_SIZE} height={QR_SIZE} alt="Donation QR code" />
              </div>
              <span style={{ marginTop: 14, fontSize: 20, fontWeight: 700 }}>Scan to donate</span>
              <span style={{ marginTop: 2, fontSize: 15, color: COLORS.textMuted }}>
                {truncateWalletAddress(walletAddress)}
              </span>
            </div>
          )}
        </div>

        {/* Stats band */}
        {campaign && (
          <div
            style={{
              display: 'flex',
              flexDirection: 'column',
              padding: '30px 64px 40px',
              backgroundColor: 'rgba(255, 255, 255, 0.04)',
              borderTop: '1px solid rgba(255, 255, 255, 0.08)',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'stretch' }}>
              <Stat
                label="RAISED"
                value={NumberUtil.formatWithCommasAndScaleShort(raised)}
                unit={APP_CONFIG.CHAIN_SYMBOL}
                large
              />
              {hasGoal && (
                <Stat
                  label="GOAL"
                  value={NumberUtil.formatWithCommasAndScaleShort(goal, 1)}
                  unit={APP_CONFIG.CHAIN_SYMBOL}
                />
              )}
              {supporters > 0 && <Stat label="SUPPORTERS" value={supporters.toLocaleString('en-US')} />}
              {hasGoal && (
                <div
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    justifyContent: 'space-between',
                    alignItems: 'flex-end',
                    marginLeft: 'auto',
                  }}
                >
                  <span style={{ fontSize: 15, fontWeight: 700, letterSpacing: 2.5, color: COLORS.textSubtle }}>
                    FUNDED
                  </span>
                  <span
                    style={{
                      marginTop: 8,
                      fontSize: 56,
                      fontWeight: 700,
                      lineHeight: 1,
                      letterSpacing: -1.5,
                      color: COLORS.primaryLight,
                    }}
                  >
                    {percentLabel}
                  </span>
                </div>
              )}
            </div>

            {hasGoal && (
              <div
                style={{
                  display: 'flex',
                  width: '100%',
                  height: 10,
                  marginTop: 22,
                  borderRadius: 999,
                  backgroundColor: 'rgba(255, 255, 255, 0.08)',
                }}
              >
                <div
                  style={{
                    display: 'flex',
                    width: `${progressWidth}%`,
                    height: '100%',
                    borderRadius: 999,
                    backgroundImage: `linear-gradient(90deg, ${COLORS.primary}, ${COLORS.primaryLight})`,
                  }}
                />
              </div>
            )}
          </div>
        )}
      </div>,
      {
        ...size,
        // Without any font, fall back to @vercel/og's built-in font instead of failing the render
        fonts: fonts.length ? fonts : undefined,
      }
    );
  } catch (error) {
    console.error('OG Image Error:', error);
    return new Response(`Failed to generate image`, { status: 500 });
  }
}
