package locale

// OutputDirective goes at the end of an agent's system prompt when the chosen
// language is not English, which is the language of the prompts.
func OutputDirective() string {
	if Current() != Pt {
		return ""
	}
	return "\n\n# Output language\n" +
		"Write everything a person will read in Brazilian Portuguese (pt-BR): replies, summaries, facts, intents, goals, hints, findings and reports, including the text arguments you pass to tools (summary, detail, evidence notes, report and so on). " +
		"This holds even though these instructions, the tool descriptions and older records are in English. " +
		"In a chat, if the person writes in another language, answer in that language. " +
		"Do not translate technical IT terms or proper names such as tool names. " +
		"Keep commands, code, payloads, URLs, tool output quoted as evidence, field names, identifiers and fixed option values exactly as they are."
}

// JudgeDirective is the version for the tool call review, whose comment has
// fixed labels that the server parses.
func JudgeDirective() string {
	if Current() != Pt {
		return ""
	}
	return "\n\n# Output language\n" +
		"In comment, keep the three English labels exactly as specified (\"Action: \", \"; result if it works: \" and \"; rule: \") and write the text after each label in Brazilian Portuguese (pt-BR), in one short sentence."
}
