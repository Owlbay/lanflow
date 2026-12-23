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

// geminiRegions are the regions where the Gemini web app is offered, in the
// alpha-3 codes its page uses: https://support.google.com/gemini/answer/13575153
// as of 2026-12-23. The Gemini API has another list. Kosovo has no ISO code;
// both that are in use are here.
var geminiRegions = regionSet(`
	ABW AGO AIA ALA ALB AND ARE ARG ARM ASM ATA ATF ATG AUS AUT AZE
	BDI BEL BEN BES BFA BGD BGR BHR BHS BIH BLM BLZ BMU BOL BRA BRB BRN BTN BWA
	CAF CAN CCK CHE CHL CIV CMR COD COG COK COL COM CPV CRI CUW CXR CYM CYP CZE
	DEU DJI DMA DNK DOM DZA ECU EGY ERI ESH ESP EST ETH FIN FJI FLK FRA FRO FSM
	GAB GBR GEO GGY GHA GIB GIN GLP GMB GNB GNQ GRC GRD GRL GTM GUF GUM GUY
	HKG HMD HND HRV HTI HUN IDN IMN IND IOT IRL IRQ ISL ISR ITA
	JAM JEY JOR JPN KAZ KEN KGZ KHM KIR KNA KOR KWT
	LAO LBN LBR LBY LCA LIE LKA LSO LTU LUX LVA
	MAC MAF MAR MCO MDA MDG MDV MEX MHL MKD MLI MLT MMR MNE MNG MNP MOZ MRT MSR MTQ MUS MWI MYS MYT
	NAM NCL NER NFK NGA NIC NIU NLD NOR NPL NRU NZL OMN
	PAK PAN PCN PER PHL PLW PNG POL PRI PRT PRY PSE PYF QAT REU ROU RWA
	SAU SDN SEN SGP SGS SHN SJM SLB SLE SLV SMR SOM SPM SRB SSD STP SUR SVK SVN SWE SWZ SXM SYC
	TCA TCD TGO THA TJK TKL TKM TLS TON TTO TUN TUR TUV TWN TZA
	UGA UKR UMI URY USA UZB VAT VCT VEN VGB VIR VNM VUT WLF WSM YEM ZAF ZMB ZWE
	XKK XKX`)

// geminiChina is on that list for Workspace accounts only.
const geminiChina = "CHN"

// geminiExcluded are the regions missing from that list. Any other code is
// one that the list may merely not have yet.
var geminiExcluded = regionSet("AFG BLR CUB IRN PRK RUS SYR")

func regionSet(codes string) map[string]bool {
	set := map[string]bool{}
	for _, code := range strings.Fields(codes) {
		set[code] = true
	}
	return set
}
