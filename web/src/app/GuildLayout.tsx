import { useEffect } from 'react';
import { Outlet, useParams } from 'react-router';
import { ShredderView } from '../features/upload/ShredderView';
import { UploadDock } from '../features/upload/UploadDock';
import { UploadProvider } from '../features/upload/UploadProvider';
import { rememberVault } from '../shared/lastVault';

/** Everything under /g/:guildId shares one upload queue, so uploads survive navigation. */
export function GuildLayout() {
  const { guildId } = useParams();
  useEffect(() => {
    if (guildId) rememberVault(guildId);
  }, [guildId]);

  return (
    <UploadProvider>
      <Outlet />
      <UploadDock />
      <ShredderView />
    </UploadProvider>
  );
}
