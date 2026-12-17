// The caller serializes loading, decoding and unloading on one worker.
#include <stdbool.h>
void *qb_load(const char *path);
bool qb_transcribe(void *context, const float *pcm, int count, char *output, int capacity);
void qb_free(void *context);

void *qb_detector(const char *path);
float qb_probability(void *detector, const float *pcm, int count);
void qb_release_detector(void *detector);
