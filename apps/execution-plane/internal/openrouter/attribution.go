package openrouter

import "net/http"

func SetAppAttribution(headers http.Header) {
	headers.Set("HTTP-Referer", "https://envai.it")
	headers.Set("X-OpenRouter-Title", "envai")
}
