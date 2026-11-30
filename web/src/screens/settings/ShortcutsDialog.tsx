import { Dialog } from "../../components/Dialog";
import { strings } from "../../strings";
import styles from "./SettingsDialog.module.css";

/** The shortcut list, opened with "?" (specs/ui/interaction-and-accessibility.md). */
export function ShortcutsDialog({ onClose }: { onClose: () => void }) {
  return (
    <Dialog title={strings.shortcuts.title} closeLabel={strings.common.close} onClose={onClose}>
      <dl className={styles.shortcuts}>
        {strings.shortcuts.list.map(([k, v]) => (
          <div key={k}>
            <dt>
              <kbd>{k}</kbd>
            </dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
    </Dialog>
  );
}
