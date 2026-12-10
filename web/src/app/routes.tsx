import type { RouteObject } from 'react-router';
import { LoginPage } from '../features/auth/LoginPage';
import { FileManager } from '../features/files/FileManager';
import { ConnectPage } from '../features/guilds/ConnectPage';
import { SharePage } from '../features/share/SharePage';
import { AppShell } from './AppShell';
import { GuildLayout } from './GuildLayout';
import { HomeRedirect } from './HomeRedirect';

export const routes: RouteObject[] = [
  {
    element: <AppShell />,
    children: [
      { index: true, element: <HomeRedirect /> },
      { path: 'login', element: <LoginPage /> },
      { path: 'connect', element: <ConnectPage /> },
      { path: 's/:token', element: <SharePage /> },
      {
        path: 'g/:guildId',
        element: <GuildLayout />,
        children: [
          { index: true, element: <FileManager section="folder" /> },
          { path: 'f/:folderId', element: <FileManager section="folder" /> },
          { path: 'recent', element: <FileManager section="recent" /> },
          { path: 'shared', element: <FileManager section="shared" /> },
          { path: 'trash', element: <FileManager section="trash" /> },
          { path: 'search', element: <FileManager section="search" /> },
        ],
      },
      { path: '*', element: <HomeRedirect /> },
    ],
  },
];
