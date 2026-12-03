package jobs

import "github.com/esharif20/wavelength/libs/go/jobclass"

// Fields a job is tagged with (libs/go/jobclass, shared with the api's
// inbox fill).
const (
	FieldSoftware  = jobclass.FieldSoftware
	FieldData      = jobclass.FieldData
	FieldML        = jobclass.FieldML
	FieldSecurity  = jobclass.FieldSecurity
	FieldInfra     = jobclass.FieldInfra
	FieldOtherEng  = jobclass.FieldOtherEng
	FieldNonTech   = jobclass.FieldNonTech
	fieldUndecided = jobclass.FieldUndecided
)

// Field tags a job from its title, then its source category.
func Field(title, category string) string { return jobclass.Field(title, category) }

// RoleType tags a job internship, placement, graduate, junior, unstated or
// experienced from its title and the level Seniority gave it (JR-51).
func RoleType(title, seniority string) string { return jobclass.RoleType(title, seniority) }
