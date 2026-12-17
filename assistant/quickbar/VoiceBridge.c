#include "VoiceBridge.h"
#include <whisper.h>
#include <stdio.h>
#include <string.h>
#include <pthread.h>

static pthread_once_t once = PTHREAD_ONCE_INIT;

// The streaming detector otherwise logs several lines for each 32 ms block.
static void log_errors(enum ggml_log_level level, const char *text, void *user_data) {
    (void)user_data;
    if (level == GGML_LOG_LEVEL_ERROR) fputs(text, stderr);
}

static void load_backends(void) {
    whisper_log_set(log_errors, NULL);
    ggml_backend_load_all_from_path(GGML_DIRECTORY);
}

void *qb_load(const char *path) {
    pthread_once(&once, load_backends);
    if (!ggml_backend_dev_by_type(GGML_BACKEND_DEVICE_TYPE_CPU)) return NULL;
    struct whisper_context_params options = whisper_context_default_params();
    return whisper_init_from_file_with_params(path, options);
}

bool qb_transcribe(void *context, const float *pcm, int count, char *output, int capacity) {
    if (!context || !pcm || count < 4000 || count > 16000 * 20 || capacity < 2) return false;
    struct whisper_full_params p = whisper_full_default_params(WHISPER_SAMPLING_GREEDY);
    p.initial_prompt = "Открой входящие. Покажи текущие задачи и результаты работы агентов. "
        "Открой дежурство. Сколько новых писем в почте? Открой поиск. Найди документы. "
        "Диагностика, состояние очереди, сроки отгрузки, главная страница.";
    p.language = "ru";
    p.n_threads = 4;
    p.greedy.best_of = 1;
    p.temperature_inc = 0;
    p.print_progress = p.print_timestamps = p.print_realtime = false;
    p.no_context = p.no_timestamps = p.single_segment = true;
    // 50 audio frames per second. Never truncate the tail of a longer request.
    p.audio_ctx = count <= 9 * 16000 ? 512 : count / 320 + 64;
    if (whisper_full(context, p, pcm, count) != 0 || whisper_full_n_segments(context) != 1)
        return false;
    const char *text = whisper_full_get_segment_text(context, 0);
    if (!text || !*text || strlen(text) >= (size_t)capacity) return false;
    snprintf(output, capacity, "%s", text);
    return true;
}

void qb_free(void *context) {
    if (context) whisper_free(context);
}

// Independent streaming state for each recording. No previous utterance influences the next.
void *qb_detector(const char *path) {
    pthread_once(&once, load_backends);
    if (!ggml_backend_dev_by_type(GGML_BACKEND_DEVICE_TYPE_CPU)) return NULL;
    struct whisper_vad_context_params p = whisper_vad_default_context_params();
    p.use_gpu = false;
    p.n_threads = 1;
    return whisper_vad_init_from_file_with_params(path, p);
}

float qb_probability(void *detector, const float *pcm, int count) {
    if (!detector || count != 512 ||
        !whisper_vad_detect_speech_no_reset(detector, pcm, count) ||
        whisper_vad_n_probs(detector) != 1) return -1;
    return whisper_vad_probs(detector)[0];
}

void qb_release_detector(void *detector) {
    if (detector) whisper_vad_free(detector);
}
