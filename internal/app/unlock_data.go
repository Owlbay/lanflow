package app

import "strings"

// What the judges know about the services beyond their pages, and what goes
// out of date with time.

// Netflix titles, checked 2026-12-23 against the isOriginal of their pages.
// A title may be withdrawn or lack a licence somewhere, hence two licensed
// ones.
const (
	netflixLicensed1 = "81280792" // LEGO Ninjago
	netflixLicensed2 = "70143836" // Breaking Bad
	netflixOriginal  = "80057281" // Stranger Things
)

// netflixClosed are the countries Netflix is not offered in:
// https://help.netflix.com/en/node/14164 as of 2026-12-23. Crimea has no code.
var netflixClosed = regionSet("CN KP RU SY")

// openAIUnlisted and anthropicUnlisted are the regions that people check
// exits for and that are missing from the lists of supported ones:
// https://developers.openai.com/api/docs/supported-countries and
// https://www.anthropic.com/legal/supported-regions, both as of 2026-12-23.
// They differ. They only qualify what the services answer: neither company
// says which regions it refuses, and a code that is on neither list may be a
// territory that counts as its country.
var (
	openAIUnlisted    = regionSet("BY CN CU HK IR KP MO RU SY VE")
	anthropicUnlisted = regionSet("AF BY CN CU HK IR KP MM MO RU SY VE YE")
)

// geminiRegions are the regions where the Gemini web app is offered, by the
// alpha-3 codes its page uses: https://support.google.com/gemini/answer/13575153
// as of 2026-12-23. The Gemini API has another list. geo.Alpha2 does not
// know all of these codes. Kosovo has no ISO code; both that are in use are
// here.
var geminiRegions = regionCodes(`
	ABW:AW AGO:AO AIA:AI ALA:AX ALB:AL AND:AD ARE:AE ARG:AR ARM:AM ASM:AS ATA:AQ ATF:TF ATG:AG AUS:AU AUT:AT AZE:AZ
	BDI:BI BEL:BE BEN:BJ BES:BQ BFA:BF BGD:BD BGR:BG BHR:BH BHS:BS BIH:BA BLM:BL BLZ:BZ BMU:BM BOL:BO BRA:BR BRB:BB
	BRN:BN BTN:BT BWA:BW
	CAF:CF CAN:CA CCK:CC CHE:CH CHL:CL CIV:CI CMR:CM COD:CD COG:CG COK:CK COL:CO COM:KM CPV:CV CRI:CR CUW:CW CXR:CX
	CYM:KY CYP:CY CZE:CZ
	DEU:DE DJI:DJ DMA:DM DNK:DK DOM:DO DZA:DZ ECU:EC EGY:EG ERI:ER ESH:EH ESP:ES EST:EE ETH:ET FIN:FI FJI:FJ FLK:FK
	FRA:FR FRO:FO FSM:FM
	GAB:GA GBR:GB GEO:GE GGY:GG GHA:GH GIB:GI GIN:GN GLP:GP GMB:GM GNB:GW GNQ:GQ GRC:GR GRD:GD GRL:GL GTM:GT GUF:GF
	GUM:GU GUY:GY
	HKG:HK HMD:HM HND:HN HRV:HR HTI:HT HUN:HU IDN:ID IMN:IM IND:IN IOT:IO IRL:IE IRQ:IQ ISL:IS ISR:IL ITA:IT
	JAM:JM JEY:JE JOR:JO JPN:JP KAZ:KZ KEN:KE KGZ:KG KHM:KH KIR:KI KNA:KN KOR:KR KWT:KW
	LAO:LA LBN:LB LBR:LR LBY:LY LCA:LC LIE:LI LKA:LK LSO:LS LTU:LT LUX:LU LVA:LV
	MAC:MO MAF:MF MAR:MA MCO:MC MDA:MD MDG:MG MDV:MV MEX:MX MHL:MH MKD:MK MLI:ML MLT:MT MMR:MM MNE:ME MNG:MN MNP:MP
	MOZ:MZ MRT:MR MSR:MS MTQ:MQ MUS:MU MWI:MW MYS:MY MYT:YT
	NAM:NA NCL:NC NER:NE NFK:NF NGA:NG NIC:NI NIU:NU NLD:NL NOR:NO NPL:NP NRU:NR NZL:NZ OMN:OM
	PAK:PK PAN:PA PCN:PN PER:PE PHL:PH PLW:PW PNG:PG POL:PL PRI:PR PRT:PT PRY:PY PSE:PS PYF:PF QAT:QA REU:RE ROU:RO
	RWA:RW
	SAU:SA SDN:SD SEN:SN SGP:SG SGS:GS SHN:SH SJM:SJ SLB:SB SLE:SL SLV:SV SMR:SM SOM:SO SPM:PM SRB:RS SSD:SS STP:ST
	SUR:SR SVK:SK SVN:SI SWE:SE SWZ:SZ SXM:SX SYC:SC
	TCA:TC TCD:TD TGO:TG THA:TH TJK:TJ TKL:TK TKM:TM TLS:TL TON:TO TTO:TT TUN:TN TUR:TR TUV:TV TWN:TW TZA:TZ
	UGA:UG UKR:UA UMI:UM URY:UY USA:US UZB:UZ VAT:VA VCT:VC VEN:VE VGB:VG VIR:VI VNM:VN VUT:VU WLF:WF WSM:WS YEM:YE
	ZAF:ZA ZMB:ZM ZWE:ZW
	XKK:XK XKX:XK`)

// geminiChina is on that list for Workspace accounts only.
const geminiChina = "CHN"

// geminiExcluded are the regions that list leaves out, and China. Any other
// code is one that the list may merely not have yet.
var geminiExcluded = regionCodes("AFG:AF BLR:BY CHN:CN CUB:CU IRN:IR PRK:KP RUS:RU SYR:SY")

func regionSet(codes string) map[string]bool {
	set := map[string]bool{}
	for code := range strings.FieldsSeq(codes) {
		set[code] = true
	}
	return set
}

// regionCodes maps the alpha-3 codes of pairs ("JPN:JP") to the alpha-2 ones.
func regionCodes(pairs string) map[string]string {
	codes := map[string]string{}
	for pair := range strings.FieldsSeq(pairs) {
		alpha3, alpha2, _ := strings.Cut(pair, ":")
		codes[alpha3] = alpha2
	}
	return codes
}
