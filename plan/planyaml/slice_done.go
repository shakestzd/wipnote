package planyaml

// SliceDone reports whether a slice needs no more work: its execution_status
// is done or superseded, or featureStatus reports its linked work item as
// done. Completing a work item does not write back to the plan, so the stored
// status alone stays "promoted". A nil featureStatus reads the stored status
// only.
func SliceDone(s PlanSlice, featureStatus func(id string) string) bool {
	if s.ExecutionStatus == "done" || s.ExecutionStatus == "superseded" {
		return true
	}
	return featureStatus != nil && s.FeatureID != "" && featureStatus(s.FeatureID) == "done"
}
