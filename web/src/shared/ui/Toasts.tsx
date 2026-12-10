import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from 'react';

export interface ToastInput {
  text: string;
  sub?: string;
  /** Shows an Undo button for a few seconds. */
  undo?: () => void;
}

interface Toast extends ToastInput {
  id: number;
}

type Push = (toast: ToastInput) => void;

const ToastContext = createContext<Push | null>(null);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const nextId = useRef(0);

  const dismiss = useCallback((id: number) => setToasts((list) => list.filter((t) => t.id !== id)), []);

  const push = useCallback<Push>(
    (toast) => {
      nextId.current += 1;
      const id = nextId.current;
      setToasts((list) => [...list, { ...toast, id }].slice(-3));
      window.setTimeout(() => dismiss(id), toast.undo ? 6000 : 3600);
    },
    [dismiss],
  );

  const value = useMemo(() => push, [push]);

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div className="toasts" aria-live="polite">
        {toasts.map((t) => (
          <div key={t.id} className="toast">
            <span className="toast__dot" />
            <div className="toast__body">
              <div className="toast__text">{t.text}</div>
              {t.sub && <div className="toast__sub">{t.sub}</div>}
            </div>
            {t.undo && (
              <button
                type="button"
                className="toast__undo"
                onClick={() => {
                  t.undo?.();
                  dismiss(t.id);
                }}
              >
                Undo
              </button>
            )}
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast(): Push {
  const push = useContext(ToastContext);
  if (!push) throw new Error('useToast must be used inside <ToastProvider>');
  return push;
}
