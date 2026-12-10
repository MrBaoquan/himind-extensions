package main

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

// 主题包由 scripts/product-help/build_topics.py 生成后同步到此目录；
// 只有 approved 主题会进入决策模型候选。
//
//go:embed assets/topics.pack.json
var topicPackJSON []byte

type topicPackTopic struct {
	ID      string `json:"id"`
	Product string `json:"product"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Intents []struct {
		Canonical string   `json:"canonical"`
		Examples  []string `json:"examples"`
	} `json:"intents"`
	Answer struct {
		Short string   `json:"short"`
		Steps []string `json:"steps"`
	} `json:"answer"`
	References []struct {
		URL string `json:"url"`
	} `json:"references"`
}

type topicPackDocument struct {
	Topics []topicPackTopic `json:"topics"`
}

var (
	topicPackOnce sync.Once
	topicPackData struct {
		Topics []topicPackTopic `json:"topics"`
	}
)

func loadTopicPack() {
	topicPackOnce.Do(func() {
		var parsed topicPackDocument
		if err := json.Unmarshal(topicPackJSON, &parsed); err != nil {
			return
		}
		topicPackData.Topics = parsed.Topics
	})
}

func topicMatchesProduct(topicProduct, product string) bool {
	if product == "" {
		return true
	}
	return strings.EqualFold(topicProduct, product) ||
		strings.Contains(strings.ToLower(topicProduct), strings.ToLower(product))
}

func approvedTopicRules(product string) []responseRule {
	loadTopicPack()
	rules := make([]responseRule, 0, len(topicPackData.Topics))
	for _, topic := range topicPackData.Topics {
		if topic.Status != "approved" || !topicMatchesProduct(topic.Product, product) {
			continue
		}
		questions := make([]string, 0, 6)
		for _, intent := range topic.Intents {
			questions = append(questions, intent.Examples...)
			if intent.Canonical != "" {
				questions = append(questions, intent.Canonical)
			}
		}
		if len(questions) == 0 {
			questions = append(questions, topic.Title)
		}
		if strings.TrimSpace(topic.Answer.Short) == "" || len(topic.References) == 0 || topic.References[0].URL == "" {
			continue
		}
		rules = append(rules, responseRule{
			Title: topic.Title, TopicID: topic.ID, Questions: questions,
			Answer: topic.Answer.Short, ReferenceURL: topic.References[0].URL,
		})
	}
	return rules
}
