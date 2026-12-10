export type Kind = 'folder' | 'image' | 'video' | 'audio' | 'doc' | 'archive';

const BY_EXT: Record<string, Kind> = {
  png: 'image', jpg: 'image', jpeg: 'image', gif: 'image', webp: 'image', svg: 'image', heic: 'image', avif: 'image', bmp: 'image',
  mp4: 'video', mov: 'video', webm: 'video', mkv: 'video', avi: 'video', m4v: 'video',
  mp3: 'audio', flac: 'audio', wav: 'audio', ogg: 'audio', m4a: 'audio', aac: 'audio',
  zip: 'archive', gz: 'archive', tgz: 'archive', zst: 'archive', '7z': 'archive', rar: 'archive', tar: 'archive', xz: 'archive', bz2: 'archive',
};

/** Classify by mime type first, then by extension; everything else is a document. */
export function kindOf(node: { kind: 'folder' | 'file'; name: string; mime?: string }): Kind {
  if (node.kind === 'folder') return 'folder';
  const mime = node.mime ?? '';
  if (mime.startsWith('image/')) return 'image';
  if (mime.startsWith('video/')) return 'video';
  if (mime.startsWith('audio/')) return 'audio';
  const ext = node.name.includes('.') ? (node.name.split('.').pop() ?? '').toLowerCase() : '';
  return BY_EXT[ext] ?? 'doc';
}

export const KIND_COLOR: Record<Kind, string> = {
  folder: 'var(--acc)',
  image: '#FF3D8B',
  video: '#3DD6FF',
  audio: '#FFB13D',
  doc: '#B9B6FF',
  archive: '#FF8A6B',
};

export const KIND_LABEL: Record<Kind, string> = {
  folder: 'Folder',
  image: 'Image',
  video: 'Video',
  audio: 'Audio',
  doc: 'Document',
  archive: 'Archive',
};

export function extensionOf(name: string): string {
  return name.includes('.') ? (name.split('.').pop() ?? '').toUpperCase() : '';
}
