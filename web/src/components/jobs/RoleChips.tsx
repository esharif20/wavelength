import { ROLE_LABEL, ROLE_TYPES, type RoleType } from "../../lib/roletype";

/**
 * Role-type allow-list as toggle chips (JR-51). None pressed allows every type, as the api reads an empty list.
 */
export function RoleChips({ value, onChange, label, disabled }: { value: RoleType[]; onChange(v: RoleType[]): void; label: string; disabled?: boolean }) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap items-center gap-1">
      <span className="t-label mr-1">{label}</span>
      {ROLE_TYPES.map((t) => {
        const on = value.includes(t);
        return (
          <button key={t} type="button" className={`chip t-tab${on ? " is-on" : ""}`} aria-pressed={on} disabled={disabled}
            onClick={() => onChange(on ? value.filter((x) => x !== t) : ROLE_TYPES.filter((x) => x === t || value.includes(x)))}>
            {ROLE_LABEL[t]}
          </button>
        );
      })}
      {value.length === 0 && <span className="t-meta">all types</span>}
    </div>
  );
}
