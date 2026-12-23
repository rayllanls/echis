package locale

func (l Lang) name() string {
	if l == Pt {
		return "Brazilian Portuguese (pt-BR)"
	}
	return "English"
}

// OutputDirective goes at the end of an agent's system prompt. The prompts are in
// Chinese and models tend to answer in the language of the instructions.
func OutputDirective() string {
	l := Current()
	if l == Source {
		return ""
	}
	return "\n\n# Output language\n" +
		"Write everything a person will read in " + l.name() + ": replies, summaries, facts, intents, goals, hints, findings and reports, including the text arguments you pass to tools (summary, detail, evidence notes, report and so on). " +
		"This holds even though these instructions, tool descriptions and older records are in Chinese. " +
		"In a chat, if the person writes in another language, answer in that language. " +
		"Keep commands, code, payloads, URLs, tool output quoted as evidence, field names, identifiers and fixed option values exactly as they are."
}

// JudgeDirective is the version for the tool call review, whose comment has
// fixed Chinese labels that the server parses.
func JudgeDirective() string {
	l := Current()
	if l == Source {
		return ""
	}
	return "\n\n# Output language\n" +
		"In comment, keep the three Chinese labels exactly as specified (实际操作：, ；成功后的后果： and ；命中规则：) and write the text after each label in " + l.name() + ", in one short sentence."
}
