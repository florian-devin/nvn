import type { LibrarySummary, RunSummary } from "../../api/types.gen";
import { StatCard, StatusMarker } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { count, percent } from "../../lib/format";
import { strings } from "../../strings";
import styles from "./ResultsScreen.module.css";

/** Stat cards of a library run (specs/ui/screens/models.md#stat-cards). */
export function LibraryCards({
  run,
  summary: s,
  onQuery,
  onSections,
}: {
  run: RunSummary;
  summary: LibrarySummary;
  onQuery: (q: string) => void;
  onSections: () => void;
}) {
  const t = strings.library.cards;
  const models = s.models.identical + s.models.mismatch + s.models.waived;
  const only = (k: "a_only" | "b_only") =>
    s.models[k] + s.families[k] + s.subckts[k] + s.encrypted[k] + s.ahdl[k] + s.params[k];
  const paired = s.columns.filter((c) => c.section_a && c.section_b).length;
  const sectionParams = s.params.mismatch + s.params.a_only + s.params.b_only;
  return (
    <div className={styles.cards}>
      <StatCard
        label={t.identical}
        marker={<StatusMarker status="identical" />}
        value={count(s.models.identical)}
        total={count(models)}
        progress={models ? s.models.identical / models : 0}
        onClick={() => onQuery("kind:model status:identical")}
      />
      <StatCard
        label={t.changes}
        marker={<StatusMarker status="mismatch" />}
        value={count(s.models.mismatch + s.families.mismatch)}
        sub={t.outside(percent(run.options.tolerance))}
        onClick={() => onQuery("kind:model status:mismatch -structural:true")}
      />
      {s.structural > 0 && (
        <StatCard
          label={t.structural}
          marker={<StatusMarker status="conn" />}
          value={count(s.structural)}
          sub={t.structuralSub}
          onClick={() => onQuery("structural:true")}
        />
      )}
      <StatCard
        label={t.aOnly}
        marker={<StatusMarker status="a-only" />}
        value={count(only("a_only"))}
        sub={t.onlySub}
        onClick={() => onQuery("status:a-only")}
      />
      <StatCard
        label={t.bOnly}
        marker={<StatusMarker status="b-only" />}
        value={count(only("b_only"))}
        sub={t.onlySub}
        onClick={() => onQuery("status:b-only")}
      />
      <StatCard
        label={t.sections}
        marker={<Icon name="graph" size={14} />}
        value={t.sectionsValue(paired, s.columns.length)}
        sub={t.sectionsSub(sectionParams)}
        onClick={onSections}
      />
    </div>
  );
}
