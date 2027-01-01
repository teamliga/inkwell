import { useMemo } from "react";
import { useSite } from "../api/content";
import { de } from "../i18n/de";
import { infoLinks, pageShown, visibleSections, type PageSlug } from "./nav";

// useNav is the navigation as far as it has content: optional areas (sponsors,
// Set Champs, …) and empty pages stay out until an admin fills them.
export function useNav() {
  const site = useSite().data;
  return useMemo(
    () => ({
      site,
      sections: visibleSections(site),
      info: infoLinks(site, de.pages.titles, de.sponsors.title),
      pageShown: (slug: PageSlug) => pageShown(slug, site),
    }),
    [site],
  );
}
