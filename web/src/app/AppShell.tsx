import { useEffect, useRef } from 'react';
import { Outlet, useLocation } from 'react-router';
import { sweepRouteBar } from '../shared/motion';

/** Wraps every route: the lime bar sweeps across the top on each navigation. */
export function AppShell() {
  const location = useLocation();
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => sweepRouteBar(bar.current), [location.pathname]);
  return (
    <>
      <div ref={bar} className="route-bar" aria-hidden="true" />
      <Outlet />
    </>
  );
}
