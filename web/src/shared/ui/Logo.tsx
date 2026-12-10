interface LogoProps {
  size?: number;
  wordmark?: boolean;
}

export function Logo({ size = 30, wordmark = true }: LogoProps) {
  return (
    <span className="logo">
      <svg width={size} height={size} viewBox="0 0 34 34" aria-hidden="true">
        <rect x="2" y="2" width="13" height="13" rx="3" fill="var(--acc)" />
        <rect x="19" y="2" width="13" height="13" rx="3" fill="none" stroke="var(--acc)" strokeWidth="2" />
        <rect x="2" y="19" width="13" height="13" rx="3" fill="none" stroke="#FF3D8B" strokeWidth="2" />
        <rect x="19" y="19" width="13" height="13" rx="3" fill="#FF3D8B" />
      </svg>
      {wordmark && <span className="logo__word">SHARDBOX</span>}
    </span>
  );
}
