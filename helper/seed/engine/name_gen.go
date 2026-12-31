package engine

// 文件职责：生成恒星专名与星表编号。使用：仅详情投影使用。边界：保持上游去重迭代器的消费顺序。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"fmt"
	"strconv"
)

// starName 职责：在前序恒星中消重。使用：依次生成名字。边界：重试上限为二百五十六。
func (s *starSlot) starName(prev []StarView) string {
	r := short(s.nameSeed)
retry:
	for range 256 {
		name := s.candidateName(r.seed())
		for len(prev) > 0 {
			p := prev[0].Name
			prev = prev[1:]
			if name == p {
				continue retry
			}
		}
		return name
	}
	return "XStar"
}

// candidateName 职责：按恒星类别选择星表或编号。使用：单次候选生成。边界：不检查重名。
func (s *starSlot) candidateName(seed int32) string {
	r := short(seed)
	q := short(r.seed())
	u := r.next()
	i := int(q.seed())
	c := constellations[i%len(constellations)]
	switch s.kind {
	case GiantStar:
		v := r.next()
		if v < .4 {
			return giants[i%len(giants)]
		}
		if v < .7 {
			return strconv.Itoa(145+q.n(11)+q.n(26)) + " " + c
		}
		k := i % 7
		name := fmt.Sprintf("%s %04d", [...]string{"HD", "HDE", "HR", "HV", "LBV", "NSV", "YSC"}[k], q.n(10000))
		if k == 4 || k == 6 {
			name += "-"
		}
		if k < 2 || k == 4 || k == 6 {
			name += fmt.Sprintf("%02d", q.n(100))
		}
		return name
	case NeutronStar, BlackHole:
		prefix := "NTR"
		if s.kind == BlackHole {
			prefix = "DSR"
		}
		return fmt.Sprintf("%s J%02d%02d%s%02d", prefix, q.n(24), q.n(60), []string{"+", "-"}[i%2], q.n(60))
	}
	if u < .6 {
		return starNames[i%len(starNames)]
	}
	if u < .93 {
		k := int(q.seed()) % len(greek)
		if len(c) > 10 {
			return letters[k] + " " + c
		}
		return greek[k] + " " + c
	}
	return strconv.Itoa(27+q.n(48)) + " " + c
}

// giants 职责：存储巨星名称。使用：名称生成器按序取模。边界：全局只读。
var giants = [...]string{
	"AH Scorpii", "Aldebaran", "Alpha Herculis", "Antares", "Arcturus", "AV Persei", "BC Cygni",
	"Betelgeuse", "BI Cygni", "BO Carinae", "Canopus", "CE Tauri", "CK Carinae", "CW Leonis",
	"Deneb", "Epsilon Aurigae", "Eta Carinae", "EV Carinae", "IX Carinae", "KW Sagittarii", "KY Cygni",
	"Mira", "Mu Cephei", "NML Cygni", "NR Vulpeculae", "PZ Cassiopeiae", "R Doradus", "R Leporis",
	"Rho Cassiopeiae", "Rigel", "RS Persei", "RT Carinae", "RU Virginis", "RW Cephei", "S Cassiopeiae",
	"S Cephei", "S Doradus", "S Persei", "SU Persei", "TV Geminorum", "U Lacertae", "UY Scuti",
	"V1185 Scorpii", "V354 Cephei", "V355 Cepheus", "V382 Carinae", "V396 Centauri", "V437 Scuti", "V509 Cassiopeiae",
	"V528 Carinae", "V602 Carinae", "V648 Cassiopeiae", "V669 Cassiopeiae", "V838 Monocerotis", "V915 Scorpii", "VV Cephei",
	"VX Sagittarii", "VY Canis Majoris", "WOH G64", "XX Persei"}

// greek 职责：存储希腊字母名称。使用：名称生成器按序取模。边界：全局只读。
var greek = [...]string{
	"Alpha", "Beta", "Gamma", "Delta", "Epsilon", "Zeta", "Eta",
	"Theta", "Iota", "Kappa", "Lambda"}

// letters 职责：存储希腊简写名称。使用：名称生成器按序取模。边界：全局只读。
var letters = [...]string{"α", "β", "γ", "δ", "ε", "ζ", "η",
	"θ", "ι", "κ", "λ"}

// constellations 职责：存储星座名称。使用：名称生成器按序取模。边界：全局只读。
var constellations = [...]string{
	"Andromedae", "Antliae", "Apodis", "Aquarii", "Aquilae", "Arae", "Arietis",
	"Aurigae", "Bootis", "Caeli", "Camelopardalis", "Cancri", "Canum Venaticorum", "Canis Majoris",
	"Canis Minoris", "Capricorni", "Carinae", "Cassiopeiae", "Centauri", "Cephei", "Ceti",
	"Chamaeleontis", "Circini", "Columbae", "Comae Berenices", "Coronae Australis", "Coronae Borealis", "Corvi",
	"Crateris", "Crucis", "Cygni", "Delphini", "Doradus", "Draconis", "Equulei",
	"Eridani", "Fornacis", "Geminorum", "Gruis", "Herculis", "Horologii", "Hydrae",
	"Hydri", "Indi", "Lacertae", "Leonis", "Leonis Minoris", "Leporis", "Librae",
	"Lupi", "Lyncis", "Lyrae", "Mensae", "Microscopii", "Monocerotis", "Muscae",
	"Normae", "Octantis", "Ophiuchii", "Orionis", "Pavonis", "Pegasi", "Persei",
	"Phoenicis", "Pictoris", "Piscium", "Piscis Austrini", "Puppis", "Pyxidis", "Reticuli",
	"Sagittae", "Sagittarii", "Scorpii", "Sculptoris", "Scuti", "Serpentis", "Sextantis",
	"Tauri", "Telescopii", "Trianguli", "Trianguli Australis", "Tucanae", "Ursae Majoris", "Ursae Minoris",
	"Velorum", "Virginis", "Volantis", "Vulpeculae"}

// starNames 职责：存储普通恒星名称。使用：名称生成器按序取模。边界：全局只读。
var starNames = [...]string{
	"Acamar", "Achernar", "Achird", "Acrab", "Acrux", "Acubens", "Adhafera",
	"Adhara", "Adhil", "Agena", "Aladfar", "Albaldah", "Albali", "Albireo",
	"Alchiba", "Alcor", "Alcyone", "Alderamin", "Aldhibain", "Aldib", "Alfecca",
	"Alfirk", "Algedi", "Algenib", "Algenubi", "Algieba", "Algjebbath", "Algol",
	"Algomeyla", "Algorab", "Alhajoth", "Alhena", "Alifa", "Alioth", "Alkaid",
	"Alkalurops", "Alkaphrah", "Alkes", "Alkhiba", "Almach", "Almeisan", "Almuredin",
	"AlNa'ir", "Alnasl", "Alnilam", "Alnitak", "Alniyat", "Alphard", "Alphecca",
	"Alpheratz", "Alrakis", "Alrami", "Alrescha", "AlRijil", "Alsahm", "Alsciaukat",
	"Alshain", "Alshat", "Alshemali", "Alsuhail", "Altair", "Altais", "Alterf",
	"Althalimain", "AlTinnin", "Aludra", "AlulaAustralis", "AlulaBorealis", "Alwaid", "Alwazn",
	"Alya", "Alzirr", "AmazonStar", "Ancha", "Anchat", "AngelStern", "Angetenar",
	"Ankaa", "Anser", "Antecanis", "Apollo", "Arich", "Arided", "Arietis",
	"Arkab", "ArkebPrior", "Arneb", "Arrioph", "AsadAustralis", "Ascella", "Aschere",
	"AsellusAustralis", "AsellusBorealis", "AsellusPrimus", "Ashtaroth", "Asmidiske", "Aspidiske", "Asterion",
	"Asterope", "Asuia", "Athafiyy", "Atik", "Atlas", "Atria", "Auva",
	"Avior", "Azelfafage", "Azha", "Azimech", "BatenKaitos", "Becrux", "Beid",
	"Bellatrix", "Benatnasch", "Biham", "Botein", "Brachium", "Bunda", "Cajam",
	"Calbalakrab", "Calx", "Canicula", "Capella", "Caph", "Castor", "Castula",
	"Cebalrai", "Ceginus", "Celaeno", "Chara", "Chertan", "Choo", "Clava",
	"CorCaroli", "CorHydrae", "CorLeonis", "Cornu", "CorScorpii", "CorSepentis", "CorTauri",
	"Coxa", "Cursa", "Cymbae", "Cynosaura", "Dabih", "DenebAlgedi", "DenebDulfim",
	"DenebelOkab", "DenebKaitos", "DenebOkab", "Denebola", "Dhalim", "Dhur", "Diadem",
	"Difda", "DifdaalAuwel", "Dnoces", "Dubhe", "Dziban", "Dzuba", "Edasich",
	"ElAcola", "Elacrab", "Electra", "Elgebar", "Elgomaisa", "ElKaprah", "ElKaridab",
	"Elkeid", "ElKhereb", "Elmathalleth", "Elnath", "ElPhekrah", "Eltanin", "Enif",
	"Erakis", "Errai", "FalxItalica", "Fidis", "Fomalhaut", "Fornacis", "FumAlSamakah",
	"Furud", "Gacrux", "Gallina", "GarnetStar", "Gemma", "Genam", "Giausar",
	"GiedePrime", "Giedi", "Gienah", "Gienar", "Gildun", "Girtab", "Gnosia",
	"Gomeisa", "Gorgona", "Graffias", "Hadar", "Hamal", "Haris", "Hasseleh",
	"Hastorang", "Hatysa", "Heka", "Hercules", "Heze", "Hoedus", "Homam",
	"HyadumPrimus", "Icalurus", "Iclarkrav", "Izar", "Jabbah", "Jewel", "Jugum",
	"Juza", "Kabeleced", "Kaff", "Kaffa", "Kaffaljidma", "Kaitain", "KalbalAkrab",
	"Kat", "KausAustralis", "KausBorealis", "KausMedia", "Keid", "KeKouan", "Kelb",
	"Kerb", "Kerbel", "KiffaBoraelis", "Kitalpha", "Kochab", "Kornephoros", "Kraz",
	"Ksora", "Kuma", "Kurhah", "Kursa", "Lesath", "Maasym", "Maaz",
	"Mabsuthat", "Maia", "Marfik", "Markab", "Marrha", "Matar", "Mebsuta",
	"Megres", "Meissa", "Mekbuda", "Menkalinan", "Menkar", "Menkent", "Menkib",
	"Merak", "Meres", "Merga", "Meridiana", "Merope", "Mesartim", "Metallah",
	"Miaplacidus", "Mimosa", "Minelauva", "Minkar", "Mintaka", "Mirac", "Mirach",
	"Miram", "Mirfak", "Mirzam", "Misam", "Mismar", "Mizar", "Muhlifain",
	"Muliphein", "Muphrid", "Muscida", "NairalSaif", "NairalZaurak", "Naos", "Nash",
	"Nashira", "Navi", "Nekkar", "Nicolaus", "Nihal", "Nodus", "Nunki",
	"Nusakan", "OculusBoreus", "Okda", "Osiris", "OsPegasi", "Palilicium", "Peacock",
	"Phact", "Phecda", "Pherkad", "PherkadMinor", "Pherkard", "Phoenice", "Phurad",
	"Pishpai", "Pleione", "Polaris", "Pollux", "Porrima", "Postvarta", "Praecipua",
	"Procyon", "Propus", "Protrygetor", "Pulcherrima", "Rana", "RanaSecunda", "Rasalas",
	"Rasalgethi", "Rasalhague", "Rasalmothallah", "RasHammel", "Rastaban", "Reda", "Regor",
	"Regulus", "Rescha", "RigilKentaurus", "RiglalAwwa", "Rotanen", "Ruchba", "Ruchbah",
	"Rukbat", "Rutilicus", "Saak", "Sabik", "Sadachbia", "Sadalbari", "Sadalmelik",
	"Sadalsuud", "Sadatoni", "Sadira", "Sadr", "Saidak", "Saiph", "Salm",
	"Sargas", "Sarin", "Sartan", "Sceptrum", "Scheat", "Schedar", "Scheddi",
	"Schemali", "Scutulum", "SeatAlpheras", "Segin", "Seginus", "Shaula", "Shedir",
	"Sheliak", "Sheratan", "Singer", "Sirius", "Sirrah", "Situla", "Skat",
	"Spica", "Sterope", "Subra", "Suha", "Suhail", "SuhailHadar", "SuhailRadar",
	"Suhel", "Sulafat", "Superba", "Svalocin", "Syrma", "Tabit", "Tais",
	"Talitha", "TaniaAustralis", "TaniaBorealis", "Tarazed", "Tarf", "TaTsun", "Taygeta",
	"Tegmen", "Tejat", "TejatPrior", "Terebellum", "Theemim", "Thuban", "Tolimann",
	"Tramontana", "Tsih", "Tureis", "Unukalhai", "Vega", "Venabulum", "Venator",
	"Vendemiatrix", "Vespertilio", "Vildiur", "Vindemiatrix", "Wasat", "Wazn", "YedPosterior",
	"YedPrior", "Zaniah", "Zaurak", "Zavijava", "ZenithStar", "Zibel", "Zosma",
	"Zubenelakrab", "ZubenElgenubi", "Zubeneschamali", "ZubenHakrabi", "Zubra"}
