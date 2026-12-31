import { Outlet } from "react-router";
import { useSite } from "../api/content";
import NotFound from "../routes/NotFound";

export function SetChampsOnly() {
  const site = useSite();
  if (site.isPending) return null;
  // Without an answer the pages show their own error rather than a 404 for a page that may exist.
  return site.data && !site.data.features?.setChamps ? <NotFound /> : <Outlet />;
}
