import { useQueryClient } from '@tanstack/react-query';
import { createContext, useCallback, useContext, useEffect, useMemo, useReducer, useRef, useState, type ReactNode } from 'react';
import { ApiError } from '../../api/client';
import { uploadFile } from '../../api/upload';
import { chunkCount } from '../../shared/chunks';
import { useToast } from '../../shared/ui/Toasts';
import { nodesKey } from '../files/api';
import { jobsToStart, newJob, queueReducer, type UploadJob } from './uploadQueue';

const CONCURRENCY = 2;

interface UploadContextValue {
  jobs: UploadJob[];
  enqueue: (files: File[], target: { guildId: string; parentId?: string }) => void;
  dismiss: (id: string) => void;
  clearFinished: () => void;
  shredderOpen: boolean;
  setShredderOpen: (open: boolean) => void;
}

const UploadContext = createContext<UploadContextValue | null>(null);

export function UploadProvider({ children }: { children: ReactNode }) {
  const [jobs, dispatch] = useReducer(queueReducer, []);
  const [shredderOpen, setShredderOpen] = useState(false);
  const files = useRef(new Map<string, File>());
  const started = useRef(new Set<string>());
  const controllers = useRef(new Map<string, AbortController>());
  const qc = useQueryClient();
  const toast = useToast();

  const enqueue = useCallback<UploadContextValue['enqueue']>((list, target) => {
    const added = list.map((file) => {
      const id = crypto.randomUUID();
      files.current.set(id, file);
      return newJob({ id, guildId: target.guildId, parentId: target.parentId, name: file.name, size: file.size });
    });
    if (added.length) dispatch({ type: 'add', jobs: added });
  }, []);

  useEffect(() => {
    for (const job of jobsToStart(jobs, CONCURRENCY)) {
      if (started.current.has(job.id)) continue;
      const file = files.current.get(job.id);
      if (!file) continue;
      started.current.add(job.id);
      const controller = new AbortController();
      controllers.current.set(job.id, controller);
      dispatch({ type: 'start', id: job.id });
      uploadFile({
        guildId: job.guildId,
        parentId: job.parentId,
        file,
        name: job.name,
        signal: controller.signal,
        onSession: (session) =>
          dispatch({ type: 'session', id: job.id, chunkSize: session.chunkSize, chunkCount: session.chunkCount, received: session.received }),
        onChunkStart: (index) => dispatch({ type: 'chunkStart', id: job.id, index }),
        onChunkProgress: (index, loaded) => dispatch({ type: 'chunkProgress', id: job.id, index, loaded }),
        onChunkStored: (receipt) => dispatch({ type: 'chunkStored', id: job.id, index: receipt.index }),
        onChunkRetry: (index) => dispatch({ type: 'chunkRetry', id: job.id, index }),
      })
        .then((node) => {
          dispatch({ type: 'done', id: job.id });
          const n = node.chunkCount || chunkCount(node.size);
          toast({ text: `${node.name} is in Discord`, sub: `${n} ${n === 1 ? 'chunk' : 'chunks'} · metadata written` });
          void qc.invalidateQueries({ queryKey: nodesKey(job.guildId) });
          void qc.invalidateQueries({ queryKey: ['guild', job.guildId] });
        })
        .catch((err: unknown) => {
          if (err instanceof DOMException && err.name === 'AbortError') return;
          const message = err instanceof ApiError ? err.message : err instanceof Error ? err.message : 'Upload failed';
          dispatch({ type: 'fail', id: job.id, error: message });
          toast({ text: `${job.name} failed`, sub: message });
        })
        .finally(() => {
          files.current.delete(job.id);
          controllers.current.delete(job.id);
        });
    }
  }, [jobs, qc, toast]);

  const dismiss = useCallback((id: string) => {
    controllers.current.get(id)?.abort();
    dispatch({ type: 'dismiss', id });
  }, []);
  const clearFinished = useCallback(() => dispatch({ type: 'clearFinished' }), []);

  const value = useMemo(
    () => ({ jobs, enqueue, dismiss, clearFinished, shredderOpen, setShredderOpen }),
    [jobs, enqueue, dismiss, clearFinished, shredderOpen],
  );
  return <UploadContext.Provider value={value}>{children}</UploadContext.Provider>;
}

export function useUploads(): UploadContextValue {
  const ctx = useContext(UploadContext);
  if (!ctx) throw new Error('useUploads must be used inside <UploadProvider>');
  return ctx;
}
