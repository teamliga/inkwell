import { Download } from "lucide-react";
import { exportPath } from "../../api/managerData";
import { de } from "../../i18n/de";
import { Button } from "../../ui";
import { useManagerContext } from "./context";
import { Panel } from "./scheduleParts";

const t = de.manager.data;

// Data is /manager/daten: the download of everything stored about the account
// and the team.
export default function Data() {
  const { slug } = useManagerContext();
  return (
    <div className="max-w-2xl">
      <Panel title={t.title}>
        <div className="flex flex-col items-start gap-3">
          <p className="text-sm">{t.intro}</p>
          <Button variant="secondary" asChild>
            <a href={exportPath(slug)} download>
              <Download />
              {t.download}
            </a>
          </Button>
          <p className="text-xs text-muted">{t.hint}</p>
        </div>
      </Panel>
    </div>
  );
}
