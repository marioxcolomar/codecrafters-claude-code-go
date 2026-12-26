package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

func main() {
	var prompt string
	flag.StringVar(&prompt, "p", "", "Prompt to send to LLM")
	flag.Parse()

	if prompt == "" {
		panic("Prompt must not be empty")
	}

	// CodeCrafters sets OPENROUTER_API_KEY and OPENROUTER_BASE_URL when it runs your tests.
	// To run your program locally, set OPENROUTER_API_KEY to your own OpenRouter key.
	apiKey := os.Getenv("OPENROUTER_API_KEY")
	baseUrl := os.Getenv("OPENROUTER_BASE_URL")
	if baseUrl == "" {
		baseUrl = "https://openrouter.ai/api/v1"
	}

	// CodeCrafters sets OPENROUTER_MODEL to anthropic/claude-haiku-4.5 when it runs your tests. Locally, you can set it to any model.
	model := os.Getenv("OPENROUTER_MODEL")
	if model == "" {
		model = "anthropic/claude-haiku-4.5"
	}

	if apiKey == "" {
		panic("OPENROUTER_API_KEY is not set. CodeCrafters sets it when you run `codecrafters test` or `codecrafters submit`. To run your program directly, set it to your own OpenRouter key.")
	}

	readTool := openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
		Name:        "Read",
		Description: openai.String("Read a file and return its content"),
		Parameters: openai.FunctionParameters{
			"type": "object",
			"properties": map[string]any{
				"file_path": map[string]any{
					"type":        "string",
					"description": "The path to the file to read",
				},
			},
			"required": []string{"file_path"},
		},
	})

	writeTool := openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
		Name:        "Write",
		Description: openai.String("Write content to a file"),
		Parameters: openai.FunctionParameters{
			"type":     "object",
			"required": []string{"file_path", "content"},
			"properties": map[string]any{
				"file_path": map[string]any{
					"type":        "string",
					"description": "The path to the file to write",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "The content to write to the file",
				},
			},
		},
	})

	bashTool := openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
		Name:        "Bash",
		Description: openai.String("Execute a shell command"),
		Parameters: openai.FunctionParameters{
			"type":     "object",
			"required": []string{"command"},
			"properties": map[string]any{
				"command": map[string]any{
					"type":        "string",
					"description": "Command to execute",
				},
			},
		},
	})

	client := openai.NewClient(option.WithAPIKey(apiKey), option.WithBaseURL(baseUrl))

	messages := []openai.ChatCompletionMessageParamUnion{
		openai.UserMessage(prompt),
	}

	for {
		resp, err := client.Chat.Completions.New(
			context.Background(),
			openai.ChatCompletionNewParams{
				Model:    model,
				Messages: messages,
				Tools:    []openai.ChatCompletionToolUnionParam{readTool, writeTool, bashTool},
			},
		)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		if len(resp.Choices) == 0 {
			fmt.Fprintln(os.Stderr, "error: no choices in response")
			os.Exit(1)
		}
		// Append response to messages
		msg := resp.Choices[0].Message
		messages = append(messages, msg.ToParam())

		if len(msg.ToolCalls) == 0 {
			fmt.Print(msg.Content)
			return
		}

		// Call tools
		for _, toolCall := range msg.ToolCalls {
			functionName := toolCall.Function.Name
			args := toolCall.Function.Arguments
			switch functionName {
			case "Read":
				type ReadParams struct {
					FilePath string `json:"file_path"`
				}
				readParams, err := getParams[ReadParams](args)
				if err != nil {
					fmt.Fprintf(os.Stderr, "error getting function parameters: %v\n", err)
					os.Exit(1)
				}
				data, err := os.ReadFile(readParams.FilePath)
				if err != nil {
					fmt.Fprintf(os.Stderr, "error reading file: %v\n", err)
					os.Exit(1)
				}
				messages = append(messages, openai.ToolMessage(string(data), toolCall.ID))

			case "Write":
				type WriteParams struct {
					FilePath string `json:"file_path"`
					Content  string `json:"content"`
				}
				writeParams, err := getParams[WriteParams](args)
				if err != nil {
					fmt.Fprintf(os.Stderr, "error getting function parameters: %v\n", err)
					os.Exit(1)
				}
				// Check file path for existing file
				dest := writeParams.FilePath
				file, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
				if err != nil {
					fmt.Fprintf(os.Stderr, "error creating file: %v\n", err)
					os.Exit(1)
				}
				defer file.Close()
				// Write to the file
				_, errWrite := file.Write([]byte(writeParams.Content))
				if errWrite != nil {
					fmt.Fprintf(os.Stderr, "error writing content to file: %v\n", err)
					os.Exit(1)
				}
				messages = append(messages, openai.ToolMessage(writeParams.Content, toolCall.ID))

			case "Bash":
				type BashParams struct {
					Command string `json:"command"`
				}
				bashParams, err := getParams[BashParams](args)
				if err != nil {
					fmt.Fprintf(os.Stderr, "error getting function parameters: %v\n", err)
					os.Exit(1)
				}
				cmd := exec.Command("bash", "-c", bashParams.Command)
				output, err := cmd.Output()
				if err != nil {
					fmt.Fprintf(os.Stderr, "error running command: %v", err)
				}
				messages = append(messages, openai.ToolMessage(string(output), toolCall.ID))
			}
		}
	}
}

func getParams[T any](input string) (T, error) {
	var output T
	err := json.Unmarshal([]byte(input), &output)
	return output, err
}
