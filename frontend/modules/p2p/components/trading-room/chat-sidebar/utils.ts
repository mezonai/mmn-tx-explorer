import { toast } from 'sonner';

import { MAX_FILE_SIZE } from '../../../constants';

export interface AttachmentPreview {
  url: string;
  file: File;
}

export const MAX_FILE_SIZE_MB = MAX_FILE_SIZE / 1024 / 1024;

export const notifyFileTooLarge = (file: File) => {
  toast.error(`File ${file.name} is too large. Max is ${MAX_FILE_SIZE_MB}MB`);
};

// SVG is the only image format that can carry scripts
export const isSvgFile = (file: File) => file.type === 'image/svg+xml' || /\.svgz?$/i.test(file.name);

export const notifySvgNotAllowed = (file: File) => {
  toast.error(`File ${file.name} is not allowed. SVG images are not supported`);
};

export const revokePreviewUrl = (preview: AttachmentPreview) => {
  if (preview.url && preview.url.startsWith('blob:')) URL.revokeObjectURL(preview.url);
};
