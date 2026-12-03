// Package headings is the job-ad section lexicon: which headings start
// responsibilities, requirements or boilerplate. Ingest's cleaner and the
// api's pasted-job reader share it, so a pasted job and an ingested one
// split the same way.
package headings

import "regexp"

// Section classes.
const (
	Other = iota
	Resp
	Req
	Boiler
)

// Heading lexicon from .tsf/research/job-sources.md §3.2. Order matters:
// boilerplate is checked first so "About the benefits" is dropped.
var (
	headBoiler = regexp.MustCompile(`(?i)\b(about (us|the company|the team|[A-Z]\w+$)|who we are|our (mission|story|values|culture)|benefits|perks|what we offer|why join|life at|compensation|salary|equal opportunit|diversity|inclusion|we are an equal|reasonable adjustment|accommodation|privacy|ai disclaimer|good stuff|sustainability|how to apply|interview process|our process|recruitment process|location)\b`)
	headResp   = regexp.MustCompile(`(?i)(what you['’]?ll (do|be doing|work on)|the role|about the role|role overview|responsibilit|your day|day[- ]to[- ]day|what you will do|in this role|your impact|you will|the job|the opportunity|key duties|duties|what the job involves|the work)`)
	headReq    = regexp.MustCompile(`(?i)(who you are|what we['’]?re looking for|looking for|requirements|required|qualifications|skills|you have|you['’]ll have|you will have|about you|experience|must[- ]have|nice to have|bonus|preferred|what we value|what we require|you might be|ideal candidate|you bring|what you bring|what excites us|what we (want|need)|you should have|we['’]d love|we['’]re after)`)
)

// Line-level boilerplate that appears outside any heading.
var lineBoiler = regexp.MustCompile(`(?i)(equal opportunit|base salary|salary ranges? (is|are)|pay range|equal employment|without regard to (race|age|gender)|reasonable adjustment|privacy (notice|policy)|protected characteristic|we are committed to (diversity|creating an inclusive)|e-verify|applicants? (with disabilities|requiring)|recruitment agenc|do not accept unsolicited)`)

// Classify reads a section heading as responsibilities, requirements,
// boilerplate or other.
func Classify(heading string) int {
	switch {
	case headBoiler.MatchString(heading) && !headReq.MatchString(heading) && !headResp.MatchString(heading):
		return Boiler
	case headReq.MatchString(heading):
		return Req
	case headResp.MatchString(heading):
		return Resp
	}
	return Other
}

// Boilerplate reports a line that is boilerplate wherever it appears.
func Boilerplate(line string) bool { return lineBoiler.MatchString(line) }
