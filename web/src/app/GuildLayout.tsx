import { Outlet } from 'react-router';
import { ShredderView } from '../features/upload/ShredderView';
import { UploadDock } from '../features/upload/UploadDock';
import { UploadProvider } from '../features/upload/UploadProvider';

/** Everything under /g/:guildId shares one upload queue, so uploads survive navigation. */
export function GuildLayout() {
  return (
    <UploadProvider>
      <Outlet />
      <UploadDock />
      <ShredderView />
    </UploadProvider>
  );
}
