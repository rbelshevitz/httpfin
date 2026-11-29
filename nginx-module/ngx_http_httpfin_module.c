/*
 * Minimal httpfin NGINX HTTP dynamic module.
 *
 * The module deliberately stays small: it observes an HTTP request at the
 * post-read/log phases and emits one bounded JSON datagram to a local Unix
 * socket. It never waits for the consumer and never owns fingerprint logic.
 */
#include <ngx_config.h>
#include <ngx_core.h>
#include <ngx_http.h>

#include <errno.h>
#include <fcntl.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>

#define httpfin_max_event 4096

typedef struct {
    ngx_flag_t enabled;
    ngx_str_t socket_path;
} ngx_http_httpfin_main_conf_t;

typedef struct {
    ngx_flag_t enabled;
} ngx_http_httpfin_loc_conf_t;

typedef struct {
    ngx_uint_t id;
    ngx_str_t handoff_status;
    u_char request_id[64];
} ngx_http_httpfin_ctx_t;

static ngx_int_t ngx_http_httpfin_preconfiguration(ngx_conf_t *cf);
static ngx_int_t ngx_http_httpfin_postconfiguration(ngx_conf_t *cf);
static void *ngx_http_httpfin_create_main_conf(ngx_conf_t *cf);
static char *ngx_http_httpfin_init_main_conf(ngx_conf_t *cf, void *conf);
static void *ngx_http_httpfin_create_loc_conf(ngx_conf_t *cf);
static char *ngx_http_httpfin_merge_loc_conf(ngx_conf_t *cf, void *parent,
    void *child);
static ngx_int_t ngx_http_httpfin_init_process(ngx_cycle_t *cycle);
static void ngx_http_httpfin_exit_process(ngx_cycle_t *cycle);
static ngx_int_t ngx_http_httpfin_connect(ngx_http_httpfin_main_conf_t *mcf,
    ngx_log_t *log);
static ngx_int_t ngx_http_httpfin_request_init(ngx_http_request_t *r);
static ngx_int_t ngx_http_httpfin_log(ngx_http_request_t *r);
static ngx_int_t ngx_http_httpfin_var_request_id(ngx_http_request_t *r,
    ngx_http_variable_value_t *v, uintptr_t data);
static ngx_int_t ngx_http_httpfin_var_status(ngx_http_request_t *r,
    ngx_http_variable_value_t *v, uintptr_t data);
static ngx_int_t ngx_http_httpfin_emit(ngx_http_request_t *r,
    ngx_http_httpfin_ctx_t *ctx, ngx_http_httpfin_main_conf_t *mcf);
static void ngx_http_httpfin_get_variable(ngx_http_request_t *r,
    ngx_str_t *value, u_char *name, size_t name_len);
static ngx_int_t ngx_http_httpfin_append(u_char **p, u_char *last,
    u_char *value, size_t len);
static ngx_int_t ngx_http_httpfin_json_string(u_char **p, u_char *last,
    ngx_str_t *value);

static ngx_int_t ngx_http_httpfin_socket = -1;
static ngx_atomic_t ngx_http_httpfin_sequence;

static ngx_command_t ngx_http_httpfin_commands[] = {
    { ngx_string("httpfin"),
      NGX_HTTP_SRV_CONF|NGX_HTTP_LOC_CONF|NGX_CONF_FLAG,
      ngx_conf_set_flag_slot,
      NGX_HTTP_LOC_CONF_OFFSET,
      offsetof(ngx_http_httpfin_loc_conf_t, enabled),
      NULL },

    { ngx_string("httpfin_socket"),
      NGX_HTTP_MAIN_CONF|NGX_CONF_TAKE1,
      ngx_conf_set_str_slot,
      NGX_HTTP_MAIN_CONF_OFFSET,
      offsetof(ngx_http_httpfin_main_conf_t, socket_path),
      NULL },

      ngx_null_command
};

static ngx_http_module_t ngx_http_httpfin_module_ctx = {
    ngx_http_httpfin_preconfiguration,
    ngx_http_httpfin_postconfiguration,
    ngx_http_httpfin_create_main_conf,
    ngx_http_httpfin_init_main_conf,
    NULL,
    NULL,
    ngx_http_httpfin_create_loc_conf,
    ngx_http_httpfin_merge_loc_conf
};

ngx_module_t ngx_http_httpfin_module = {
    NGX_MODULE_V1,
    &ngx_http_httpfin_module_ctx,
    ngx_http_httpfin_commands,
    NGX_HTTP_MODULE,
    NULL,
    NULL,
    ngx_http_httpfin_init_process,
    NULL,
    NULL,
    ngx_http_httpfin_exit_process,
    NULL,
    NGX_MODULE_V1_PADDING
};

static ngx_http_variable_t ngx_http_httpfin_variables[] = {
    { ngx_string("httpfin_request_id"), NULL,
      ngx_http_httpfin_var_request_id, 0, NGX_HTTP_VAR_NOCACHEABLE, 0 },
    { ngx_string("httpfin_handoff_status"), NULL,
      ngx_http_httpfin_var_status, 0, NGX_HTTP_VAR_NOCACHEABLE, 0 },
      ngx_http_null_variable
};

static ngx_int_t
ngx_http_httpfin_preconfiguration(ngx_conf_t *cf)
{
    ngx_http_variable_t *var, *v;
    ngx_http_variable_t *added;

    for (v = ngx_http_httpfin_variables; v->name.len; v++) {
        var = ngx_http_add_variable(cf, &v->name, v->flags);
        if (var == NULL) {
            return NGX_ERROR;
        }
        var->get_handler = v->get_handler;
        var->data = v->data;
    }

    /* Keep the local copy referenced so older NGINX headers do not warn. */
    added = var;
    (void) added;
    return NGX_OK;
}

static ngx_int_t
ngx_http_httpfin_postconfiguration(ngx_conf_t *cf)
{
    ngx_http_core_main_conf_t *cmcf;
    ngx_http_handler_pt *h;

    cmcf = ngx_http_conf_get_module_main_conf(cf, ngx_http_core_module);
    h = ngx_array_push(&cmcf->phases[NGX_HTTP_POST_READ_PHASE].handlers);
    if (h == NULL) {
        return NGX_ERROR;
    }
    *h = ngx_http_httpfin_request_init;

    h = ngx_array_push(&cmcf->phases[NGX_HTTP_LOG_PHASE].handlers);
    if (h == NULL) {
        return NGX_ERROR;
    }
    *h = ngx_http_httpfin_log;
    return NGX_OK;
}

static void *
ngx_http_httpfin_create_main_conf(ngx_conf_t *cf)
{
    ngx_http_httpfin_main_conf_t *mcf;

    mcf = ngx_pcalloc(cf->pool, sizeof(*mcf));
    if (mcf == NULL) {
        return NULL;
    }
    mcf->enabled = NGX_CONF_UNSET;
    ngx_str_null(&mcf->socket_path);
    return mcf;
}

static char *
ngx_http_httpfin_init_main_conf(ngx_conf_t *cf, void *conf)
{
    ngx_http_httpfin_main_conf_t *mcf = conf;

    if (mcf->enabled == NGX_CONF_UNSET) {
        mcf->enabled = 1;
    }
    if (mcf->socket_path.len == 0) {
        ngx_str_set(&mcf->socket_path, "/run/httpfin/events.sock");
    }
    return NGX_CONF_OK;
}

static void *
ngx_http_httpfin_create_loc_conf(ngx_conf_t *cf)
{
    ngx_http_httpfin_loc_conf_t *lcf;

    lcf = ngx_pcalloc(cf->pool, sizeof(*lcf));
    if (lcf == NULL) {
        return NULL;
    }
    lcf->enabled = NGX_CONF_UNSET;
    return lcf;
}

static char *
ngx_http_httpfin_merge_loc_conf(ngx_conf_t *cf, void *parent, void *child)
{
    ngx_http_httpfin_loc_conf_t *prev = parent;
    ngx_http_httpfin_loc_conf_t *conf = child;

    ngx_conf_merge_value(conf->enabled, prev->enabled, NGX_CONF_UNSET);
    return NGX_CONF_OK;
}

static ngx_int_t
ngx_http_httpfin_init_process(ngx_cycle_t *cycle)
{
    ngx_http_httpfin_main_conf_t *mcf;

    mcf = ngx_http_cycle_get_module_main_conf(cycle,
                                              ngx_http_httpfin_module);
    if (mcf == NULL) {
        ngx_log_error(NGX_LOG_WARN, cycle->log, 0,
                      "httpfin: HTTP main configuration is unavailable");
        return NGX_OK;
    }
    if (!mcf->enabled || mcf->socket_path.len == 0) {
        return NGX_OK;
    }
    if (mcf->socket_path.len >= sizeof(struct sockaddr_un) -
        offsetof(struct sockaddr_un, sun_path)) {
        ngx_log_error(NGX_LOG_EMERG, cycle->log, 0,
                      "httpfin_socket path is too long");
        return NGX_ERROR;
    }

    (void) ngx_http_httpfin_connect(mcf, cycle->log);
    return NGX_OK;
}

static ngx_int_t
ngx_http_httpfin_connect(ngx_http_httpfin_main_conf_t *mcf, ngx_log_t *log)
{
    int flags;
    struct sockaddr_un address;

    if (mcf == NULL || mcf->socket_path.len == 0 ||
        mcf->socket_path.len >= sizeof(address.sun_path)) {
        return NGX_ERROR;
    }
    if (ngx_http_httpfin_socket != -1) {
        close(ngx_http_httpfin_socket);
        ngx_http_httpfin_socket = -1;
    }
    ngx_http_httpfin_socket = socket(AF_UNIX, SOCK_DGRAM, 0);
    if (ngx_http_httpfin_socket == -1) {
        ngx_log_error(NGX_LOG_WARN, log, ngx_errno,
                      "httpfin: socket() failed");
        return NGX_ERROR;
    }
    flags = fcntl(ngx_http_httpfin_socket, F_GETFL, 0);
    if (flags == -1 || fcntl(ngx_http_httpfin_socket, F_SETFL, flags | O_NONBLOCK) == -1) {
        ngx_log_error(NGX_LOG_WARN, log, ngx_errno,
                      "httpfin: cannot set non-blocking socket");
        close(ngx_http_httpfin_socket);
        ngx_http_httpfin_socket = -1;
        return NGX_ERROR;
    }
    ngx_memzero(&address, sizeof(address));
    address.sun_family = AF_UNIX;
    ngx_memcpy(address.sun_path, mcf->socket_path.data, mcf->socket_path.len);
    if (connect(ngx_http_httpfin_socket, (struct sockaddr *) &address,
                offsetof(struct sockaddr_un, sun_path) + mcf->socket_path.len + 1) == -1) {
        ngx_log_error(NGX_LOG_WARN, log, ngx_errno,
                      "httpfin: connect(%V) failed; events will be dropped",
                      &mcf->socket_path);
        close(ngx_http_httpfin_socket);
        ngx_http_httpfin_socket = -1;
        return NGX_ERROR;
    }
    ngx_log_error(NGX_LOG_NOTICE, log, 0,
                  "httpfin: connected to %V", &mcf->socket_path);
    return NGX_OK;
}

static void
ngx_http_httpfin_exit_process(ngx_cycle_t *cycle)
{
    (void) cycle;
    if (ngx_http_httpfin_socket != -1) {
        close(ngx_http_httpfin_socket);
        ngx_http_httpfin_socket = -1;
    }
}

static ngx_int_t
ngx_http_httpfin_request_init(ngx_http_request_t *r)
{
    ngx_http_httpfin_loc_conf_t *lcf;
    ngx_http_httpfin_ctx_t *ctx;
    ngx_uint_t id;

    if (r != r->main) {
        return NGX_DECLINED;
    }
    lcf = ngx_http_get_module_loc_conf(r, ngx_http_httpfin_module);
    if (lcf == NULL || lcf->enabled != 1) {
        return NGX_DECLINED;
    }
    ctx = ngx_http_get_module_ctx(r, ngx_http_httpfin_module);
    if (ctx != NULL) {
        return NGX_DECLINED;
    }
    ctx = ngx_pcalloc(r->pool, sizeof(*ctx));
    if (ctx == NULL) {
        return NGX_ERROR;
    }
    id = (ngx_uint_t) ngx_atomic_fetch_add(&ngx_http_httpfin_sequence, 1);
    ctx->id = id;
    ngx_snprintf(ctx->request_id, sizeof(ctx->request_id), "%P-%ui%Z",
                 ngx_pid, id);
    ngx_str_set(&ctx->handoff_status, "not_sent");
    ngx_http_set_ctx(r, ctx, ngx_http_httpfin_module);
    return NGX_DECLINED;
}

static ngx_int_t
ngx_http_httpfin_log(ngx_http_request_t *r)
{
    ngx_http_httpfin_main_conf_t *mcf;
    ngx_http_httpfin_loc_conf_t *lcf;
    ngx_http_httpfin_ctx_t *ctx;

    if (r != r->main) {
        return NGX_DECLINED;
    }
    lcf = ngx_http_get_module_loc_conf(r, ngx_http_httpfin_module);
    if (lcf == NULL || lcf->enabled != 1) {
        return NGX_DECLINED;
    }
    ctx = ngx_http_get_module_ctx(r, ngx_http_httpfin_module);
    if (ctx == NULL) {
        return NGX_DECLINED;
    }
    mcf = ngx_http_get_module_main_conf(r, ngx_http_httpfin_module);
    (void) ngx_http_httpfin_emit(r, ctx, mcf);
    return NGX_DECLINED;
}

static ngx_int_t
ngx_http_httpfin_var_request_id(ngx_http_request_t *r,
    ngx_http_variable_value_t *v, uintptr_t data)
{
    ngx_http_httpfin_ctx_t *ctx;
    (void) data;
    ctx = ngx_http_get_module_ctx(r, ngx_http_httpfin_module);
    if (ctx == NULL) {
        v->not_found = 1;
        return NGX_OK;
    }
    v->data = ctx->request_id;
    v->len = ngx_strlen(ctx->request_id);
    v->valid = 1;
    v->no_cacheable = 1;
    return NGX_OK;
}

static ngx_int_t
ngx_http_httpfin_var_status(ngx_http_request_t *r,
    ngx_http_variable_value_t *v, uintptr_t data)
{
    ngx_http_httpfin_ctx_t *ctx;
    ngx_http_httpfin_main_conf_t *mcf;
    (void) data;
    ctx = ngx_http_get_module_ctx(r, ngx_http_httpfin_module);
    if (ctx == NULL) {
        v->not_found = 1;
        return NGX_OK;
    }
    /*
     * Access-log variables can be evaluated before handlers registered in
     * NGX_HTTP_LOG_PHASE. Emit lazily here so the handoff status and the
     * datagram describe the same request. The log-phase handler remains as a
     * fallback for configurations that do not reference this variable.
     */
    if (ctx->handoff_status.len == sizeof("not_sent") - 1 &&
        ngx_strncmp(ctx->handoff_status.data, "not_sent",
                    sizeof("not_sent") - 1) == 0) {
        mcf = ngx_http_get_module_main_conf(r, ngx_http_httpfin_module);
        (void) ngx_http_httpfin_emit(r, ctx, mcf);
    }
    v->data = ctx->handoff_status.data;
    v->len = ctx->handoff_status.len;
    v->valid = 1;
    v->no_cacheable = 1;
    return NGX_OK;
}

static ngx_int_t
ngx_http_httpfin_emit(ngx_http_request_t *r, ngx_http_httpfin_ctx_t *ctx,
    ngx_http_httpfin_main_conf_t *mcf)
{
    u_char event[httpfin_max_event], *p, *last;
    u_char status[NGX_INT_T_LEN], *status_end;
    ngx_str_t method, uri, host, ua, remote, request_time, bytes_sent,
              request_length, upstream_addr, upstream_status,
              upstream_response_time, upstream_connect_time,
              upstream_header_time,
              protocol, tls_version, sni, alpn, session_id, authorization, cookie,
              content_type, request_id_header, forwarded_for,
              forwarded_proto, sec_ch_ua, sec_ch_ua_mobile,
              sec_ch_ua_platform, sec_ch_ua_model, sec_ch_ua_form_factors;
    ssize_t n;

    if (ngx_http_httpfin_socket == -1 &&
        ngx_http_httpfin_connect(mcf, r->connection->log) != NGX_OK) {
        ngx_str_set(&ctx->handoff_status, "unavailable");
        return NGX_DECLINED;
    }

    method = r->method_name;
    uri = r->unparsed_uri;
    ngx_str_null(&host);
    if (r->headers_in.host) {
        host = r->headers_in.host->value;
    }
    ngx_str_null(&ua);
    if (r->headers_in.user_agent) {
        ua = r->headers_in.user_agent->value;
    }
    remote = r->connection->addr_text;
    ngx_http_httpfin_get_variable(r, &request_time,
                                  (u_char *) "request_time",
                                  sizeof("request_time") - 1);
    ngx_http_httpfin_get_variable(r, &bytes_sent,
                                  (u_char *) "bytes_sent",
                                  sizeof("bytes_sent") - 1);
    ngx_http_httpfin_get_variable(r, &request_length,
                                  (u_char *) "request_length",
                                  sizeof("request_length") - 1);
    ngx_http_httpfin_get_variable(r, &upstream_addr,
                                  (u_char *) "upstream_addr",
                                  sizeof("upstream_addr") - 1);
    ngx_http_httpfin_get_variable(r, &upstream_status,
                                  (u_char *) "upstream_status",
                                  sizeof("upstream_status") - 1);
    ngx_http_httpfin_get_variable(r, &upstream_response_time,
                                  (u_char *) "upstream_response_time",
                                  sizeof("upstream_response_time") - 1);
    ngx_http_httpfin_get_variable(r, &upstream_connect_time,
                                  (u_char *) "upstream_connect_time",
                                  sizeof("upstream_connect_time") - 1);
    ngx_http_httpfin_get_variable(r, &upstream_header_time,
                                  (u_char *) "upstream_header_time",
                                  sizeof("upstream_header_time") - 1);
    ngx_http_httpfin_get_variable(r, &protocol,
                                  (u_char *) "server_protocol",
                                  sizeof("server_protocol") - 1);
    ngx_http_httpfin_get_variable(r, &tls_version,
                                  (u_char *) "ssl_protocol",
                                  sizeof("ssl_protocol") - 1);
    ngx_http_httpfin_get_variable(r, &sni,
                                  (u_char *) "ssl_server_name",
                                  sizeof("ssl_server_name") - 1);
    ngx_http_httpfin_get_variable(r, &alpn,
                                  (u_char *) "ssl_alpn_protocol",
                                  sizeof("ssl_alpn_protocol") - 1);
    ngx_http_httpfin_get_variable(r, &session_id,
                                  (u_char *) "http_x_httpfin_session",
                                  sizeof("http_x_httpfin_session") - 1);
    ngx_str_null(&authorization);
    ngx_str_null(&cookie);
    {
        ngx_str_t raw;
        ngx_http_httpfin_get_variable(r, &raw, (u_char *) "http_authorization",
                                      sizeof("http_authorization") - 1);
        if (raw.len != 0) {
            ngx_str_set(&authorization, "[present]");
        }
        ngx_http_httpfin_get_variable(r, &raw, (u_char *) "http_cookie",
                                      sizeof("http_cookie") - 1);
        if (raw.len != 0) {
            ngx_str_set(&cookie, "[present]");
        }
    }
    ngx_http_httpfin_get_variable(r, &content_type,
                                  (u_char *) "http_content_type",
                                  sizeof("http_content_type") - 1);
    ngx_http_httpfin_get_variable(r, &request_id_header,
                                  (u_char *) "http_x_request_id",
                                  sizeof("http_x_request_id") - 1);
    ngx_http_httpfin_get_variable(r, &forwarded_for,
                                  (u_char *) "http_x_forwarded_for",
                                  sizeof("http_x_forwarded_for") - 1);
    ngx_http_httpfin_get_variable(r, &forwarded_proto,
                                  (u_char *) "http_x_forwarded_proto",
                                  sizeof("http_x_forwarded_proto") - 1);
    ngx_http_httpfin_get_variable(r, &sec_ch_ua,
                                  (u_char *) "http_sec_ch_ua",
                                  sizeof("http_sec_ch_ua") - 1);
    ngx_http_httpfin_get_variable(r, &sec_ch_ua_mobile,
                                  (u_char *) "http_sec_ch_ua_mobile",
                                  sizeof("http_sec_ch_ua_mobile") - 1);
    ngx_http_httpfin_get_variable(r, &sec_ch_ua_platform,
                                  (u_char *) "http_sec_ch_ua_platform",
                                  sizeof("http_sec_ch_ua_platform") - 1);
    ngx_http_httpfin_get_variable(r, &sec_ch_ua_model,
                                  (u_char *) "http_sec_ch_ua_model",
                                  sizeof("http_sec_ch_ua_model") - 1);
    ngx_http_httpfin_get_variable(r, &sec_ch_ua_form_factors,
                                  (u_char *) "http_sec_ch_ua_form_factors",
                                  sizeof("http_sec_ch_ua_form_factors") - 1);
    p = event;
    last = event + sizeof(event);

#define HTTPFIN_APPEND_LITERAL(value)                                           \
    if (ngx_http_httpfin_append(&p, last, (u_char *) (value),                  \
                                sizeof(value) - 1) != NGX_OK)                   \
    {                                                                            \
        goto oversize;                                                          \
    }

    HTTPFIN_APPEND_LITERAL("{\"version\":1,\"request_id\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &(ngx_str_t) {
        ngx_strlen(ctx->request_id), ctx->request_id }) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"method\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &method) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"uri\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &uri) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"host\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &host) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"user_agent\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &ua) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"remote_addr\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &remote) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"status\":");
    status_end = ngx_snprintf(status, sizeof(status), "%ui",
                              (ngx_uint_t) r->headers_out.status);
    if (ngx_http_httpfin_append(&p, last, status,
                                (size_t) (status_end - status)) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL(",\"request_time\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &request_time) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"bytes_sent\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &bytes_sent) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"request_length\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &request_length) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"upstream_addr\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &upstream_addr) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"upstream_status\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &upstream_status) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"upstream_response_time\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &upstream_response_time) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"upstream_connect_time\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &upstream_connect_time) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"upstream_header_time\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &upstream_header_time) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"protocol\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &protocol) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"tls_version\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &tls_version) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"sni\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &sni) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"alpn\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &alpn) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"session_id\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &session_id) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"headers\":{");
    HTTPFIN_APPEND_LITERAL("\"authorization\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &authorization) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"cookie\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &cookie) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"content-type\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &content_type) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"sec-ch-ua\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &sec_ch_ua) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"sec-ch-ua-mobile\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &sec_ch_ua_mobile) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"sec-ch-ua-platform\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &sec_ch_ua_platform) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"sec-ch-ua-model\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &sec_ch_ua_model) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"sec-ch-ua-form-factors\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &sec_ch_ua_form_factors) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"x-request-id\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &request_id_header) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"x-forwarded-for\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &forwarded_for) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\",\"x-forwarded-proto\":\"");
    if (ngx_http_httpfin_json_string(&p, last, &forwarded_proto) != NGX_OK) {
        goto oversize;
    }
    HTTPFIN_APPEND_LITERAL("\"}}\n");

#undef HTTPFIN_APPEND_LITERAL

    n = send(ngx_http_httpfin_socket, event, p - event, MSG_DONTWAIT | MSG_NOSIGNAL);
    if (n == (ssize_t) (p - event)) {
        ngx_str_set(&ctx->handoff_status, "sent");
    } else if (errno == EAGAIN || errno == EWOULDBLOCK) {
        ngx_str_set(&ctx->handoff_status, "dropped_backpressure");
    } else {
        ngx_str_set(&ctx->handoff_status, "dropped_error");
        close(ngx_http_httpfin_socket);
        ngx_http_httpfin_socket = -1;
    }
    return NGX_OK;

oversize:
#undef HTTPFIN_APPEND_LITERAL
    ngx_str_set(&ctx->handoff_status, "oversize");
    return NGX_DECLINED;
}

static ngx_int_t
ngx_http_httpfin_append(u_char **p, u_char *last, u_char *value, size_t len)
{
    if (len > (size_t) (last - *p)) {
        return NGX_ERROR;
    }
    ngx_memcpy(*p, value, len);
    *p += len;
    return NGX_OK;
}

static void
ngx_http_httpfin_get_variable(ngx_http_request_t *r, ngx_str_t *value,
    u_char *name, size_t name_len)
{
    ngx_str_t variable_name;
    ngx_http_variable_value_t *variable;

    variable_name.data = name;
    variable_name.len = name_len;
    variable = ngx_http_get_variable(r, &variable_name,
                                      ngx_hash_key_lc(name, name_len));
    if (variable == NULL || variable->not_found) {
        ngx_str_null(value);
        return;
    }
    value->data = variable->data;
    value->len = variable->len;
}

static ngx_int_t
ngx_http_httpfin_json_string(u_char **p, u_char *last, ngx_str_t *value)
{
    u_char *data, *end;
    u_char c;
    size_t needed;

    data = value->data;
    for (end = data + value->len; data < end; data++) {
        c = *data;
        needed = (c == '\\' || c == '"' || c == '\n' || c == '\r'
                  || c == '\t' || c < 0x20) ? 2 : 1;
        if (needed > (size_t) (last - *p)) {
            return NGX_ERROR;
        }
        if (c == '\\' || c == '"') {
            *(*p)++ = '\\';
        }
        if (c == '\n' || c == '\r' || c == '\t') {
            *(*p)++ = '\\';
            *(*p)++ = (c == '\n') ? 'n' : (c == '\r' ? 'r' : 't');
        } else if (c < 0x20) {
            *(*p)++ = '?';
        } else {
            *(*p)++ = c;
        }
    }
    return NGX_OK;
}
