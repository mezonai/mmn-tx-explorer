import { CHAT_ATTACHMENT_TYPES, CHAT_IMAGE_MIME_TYPES } from './constants';
import { LinkLocation, OrderStatus } from './types';

/**
 * Check a file the user wants to attach in the trading room chat against the allowlist.
 * Both the extension and the MIME type the browser reports must be on the list.
 * Browsers derive that MIME type from the extension, not the contents: an SVG renamed to `.png` passes,
 * but it is then uploaded and served as `image/png`, so it never runs as SVG.
 */
export const isAllowedChatAttachment = (file: File): boolean => {
  const ext = file.name.includes('.') ? file.name.split('.').pop()!.toLowerCase() : '';
  const allowedMimeTypes = CHAT_ATTACHMENT_TYPES.get(ext);
  if (!allowedMimeTypes) return false;
  return file.type === '' || allowedMimeTypes.includes(file.type.toLowerCase());
};

/**
 * Whether a received attachment can be shown inline as an image.
 * The sender controls `filetype`, so only raster formats are trusted; SVG is shown as a file instead.
 */
export const isChatImageAttachment = (filetype?: string): boolean => {
  const mimeType = (filetype ?? '').split(';')[0].trim().toLowerCase();
  return CHAT_IMAGE_MIME_TYPES.includes(mimeType);
};

export const getOrderStatusLabel = (status: OrderStatus): string => {
  return String(status).replace(/_/g, ' ');
};

export const getOrderStatusInfo = (type: OrderStatus) => {
  switch (type) {
    case OrderStatus.OPEN:
      return 'success';
    case OrderStatus.FAILED:
      return 'error';
    case OrderStatus.PENDING:
      return 'warning';
    case OrderStatus.CONFIRMED:
    case OrderStatus.COMPLETED:
      return 'info';
    case OrderStatus.CANCELED:
      return 'brand';
    case OrderStatus.WAITING_TRANSFER:
      return 'primary';
    case OrderStatus.EXPIRED:
      return 'secondary';
    default:
      return 'default';
  }
};
export const formatChatTime = (timestamp: number) => {
  const date = new Date(timestamp * 1000);
  return date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
};

export const isSameDay = (ts1: number, ts2: number) => {
  const date1 = new Date(ts1 * 1000);
  const date2 = new Date(ts2 * 1000);

  return date1.toDateString() === date2.toDateString();
};

export const formatCurrency = (num: number): string => {
  if (!num) return '';
  return new Intl.NumberFormat('en-US').format(num);
};
export const findLinkPositions = (text: string): LinkLocation[] => {
  const urlRegex = /((https?:\/\/[^\s]+)|(www\.[^\s]+)|([a-zA-Z0-9-]+\.(com|vn|net|org|edu|gov|io)\b[^\s]*))/gi;

  const results: LinkLocation[] = [];
  let match: RegExpExecArray | null;

  while ((match = urlRegex.exec(text)) !== null) {
    const foundUrl = match[0];

    const cleanUrl = foundUrl.replace(/[.,;!?)]+$/, '');

    const startIndex = match.index;
    const endIndex = startIndex + cleanUrl.length;

    results.push({
      url: cleanUrl,
      start: startIndex,
      end: endIndex,
    });
  }

  return results;
};
export const generateMarkdownPayload = (text: string) => {
  const links = findLinkPositions(text);
  if (links.length === 0) return undefined;

  return links.map((link) => ({
    s: link.start,
    e: link.end,
    type: 'lk',
  }));
};

export const createTrackOrderComponents = (url: string) => [
  {
    components: [
      {
        id: '',
        type: 1,
        component: {
          label: '📦 Track My Order',
          style: 3,
          url,
        },
      },
    ],
  },
];
