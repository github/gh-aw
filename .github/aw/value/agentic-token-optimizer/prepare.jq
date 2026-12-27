# Project independently reviewed local receipts into the native evidence format.
# No discovery, pricing, quality judging, comparison or attribution here.
def nonblank: type == "string" and test("\\S");
def positive_id: type == "number" and . > 0 and floor == .;
def ids: type == "array" and all(.[]; nonblank) and length == (unique | length);
def withheld($reason): {coverage:"unavailable", reason:$reason};
def fully_priced:
  .coverage == "complete" and (.requests | ids) and (.charges | type == "array") and
  ([.charges[].id] | ids) and ((.requests | sort) == ([.charges[].id] | sort));

def evidence:
  if (.observed_at | fromdateiso8601) > ($recipe[0].end + "T12:00:00Z" | fromdateiso8601)
    then withheld("evidence_after_cutoff")
  elif (.eligibility | nonblank | not) then error("eligibility decision required")
  elif .eligibility != "eligible" then withheld(.eligibility)
  elif (.context | nonblank | not) then withheld("comparison_context_missing")
  elif (.slots | type != "array" or length != 3) then withheld("three_target_runs_required")
  elif any(.slots[]; (.target_run_id | positive_id | not)) then error("invalid target_run_id")
  elif any(.slots[]; (.cost | fully_priced | not)) then
    {coverage:"partial", reason:"target_cost_incomplete"}
  elif any(.slots[].cost.charges[]; (.aic | type != "number" or (isfinite | not) or . < 0)) then
    error("complete cost requires a finite nonnegative AIC")
  elif any(.slots[]; (.expected | ids | not) or (.expected | length == 0)) then
    withheld("independent_work_oracle_missing")
  elif any(.slots[]; (.observed | ids | not)) then withheld("quality_evidence_incomplete")
  elif any(.slots[]; (.expected | sort) != (.observed | sort)) then withheld("useful_work_not_preserved")
  else {
    coverage:"available",
    population:[.slots | to_entries[] | .key as $i | .value.expected[] | "\($i + 1):\(.)"],
    values:[.slots[] | [.cost.charges[].aic] | add // 0]
  } end;

if .repository != "github.com/github/gh-aw" or (.observations | type != "array") then
  error("expected owner repository and observations array")
elif ([.observations[].slots[]?.target_run_id] | length != (unique | length)) then
  error("target run reused; resolve overlapping subjects as unavailable")
else {
  version:1, repository, observations:[.observations[] |
    if (.run_id | positive_id | not) then error("invalid optimizer run_id") else . end |
    if .phase != "baseline" and .phase != "outcome" then error("paired phase required") else . end |
    "https://github.com/github/gh-aw/actions/runs/\(.run_id)/attempts/1" as $subject |
    {id:"\(.run_id):\(.phase)", workflow:"agentic-token-optimizer", metric:"matched-target-aic-v1",
     scope:"run", subject:$subject, run_id, phase, at, observed_at, context, references} + evidence]
} end
