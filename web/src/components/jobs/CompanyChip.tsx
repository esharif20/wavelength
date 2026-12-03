import { memo } from "react";
import { chipDetail, chipText, useCompanyFacts } from "../../lib/companyfacts";
import { useJobs } from "./JobRadar";

/** One small chip on a job row: the company's size band and hiring growth ("Scale-up ↑"), from facts only. */
// Memoised on the id: a dial drag re-renders the rows it re-scores, and the chip never changes with a score.
export const CompanyChip = memo(function CompanyChip({ id }: { id: string | undefined }) {
  const { api } = useJobs();
  const f = useCompanyFacts(api, id);
  const text = chipText(f);
  if (!f || !text) return null;
  const detail = chipDetail(f);
  return <span className="pill t-label" data-testid="company-chip" title={detail}>{text}</span>;
});
