import { useEffect, useRef } from 'react';
import { Icon, type IconName } from '../../shared/ui/Icon';

export interface MenuItem {
  label: string;
  icon: IconName;
  hint?: string;
  danger?: boolean;
  onSelect: () => void;
}

interface Props {
  x: number;
  y: number;
  label: string;
  items: MenuItem[];
  onClose: () => void;
}

export function ContextMenu({ x, y, label, items, onClose }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    ref.current?.querySelector<HTMLButtonElement>('button')?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  return (
    <>
      <button type="button" className="menu__scrim" aria-label="Close menu" onClick={onClose} />
      <div ref={ref} className="menu" role="menu" aria-label={label} style={{ top: y, left: x }}>
        {items.map((item) => (
          <button
            type="button"
            role="menuitem"
            key={item.label}
            className={`menu__item${item.danger ? ' menu__item--danger' : ''}`}
            onClick={() => {
              onClose();
              item.onSelect();
            }}
          >
            <Icon name={item.icon} size={16} strokeWidth={2} />
            <span>{item.label}</span>
            {item.hint && <span className="menu__hint mono">{item.hint}</span>}
          </button>
        ))}
      </div>
    </>
  );
}
