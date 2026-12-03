## Evaluating models and prompts

The self-hosted backend provides Go commands for page generation, image generation and asset extraction. Run these from `backend/`.

### Running evals

Place screenshots in `EVALS_DIR/inputs` (default `./evals_data/inputs`). Supply a stack and the exact model label from the backend's `/models` endpoint. Outputs are written to `EVALS_DIR/results`.

```sh
go run ./cmd/run-evals --stack html_tailwind --model 'gpt-5.4-mini (low thinking)'
go run ./cmd/image-evals --prompt-file prompts.json --model z_image_turbo --output-root ./image-results
go run ./cmd/asset-benchmark --live --output-dir ./benchmark-results
```

The first command uses the configured model credentials. The second uses Replicate and reads a JSON array of prompt strings or objects with a `prompt` field. The benchmark uses Gemini and requires the explicit paid-call opt-in `--live`. Its output includes scores, crops, overlays and an HTML report.

To browse older results, set `EVALS_EXTRA_RESULTS_DIRS` before starting the backend. For example, `/srv/evals/2024:/srv/evals/2025` adds two directories on Linux. In Windows, separate entries with a semicolon. You may configure a directory containing HTML results directly or a parent containing result folders. Single-folder viewing continues to pair results with PNG files in `EVALS_DIR/inputs`.

### Rating evals

In order to view and rate the outputs, visit your front-end at `/evals`.

- Rate each output on a scale of 1-4
- You can also print the page as PDF to share your results with others.

Generally, I run three tests for each model/prompt + stack combo and take the average score out of those tests to evaluate.
