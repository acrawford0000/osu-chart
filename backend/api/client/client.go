package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"project/backend/api/apierror"
	"project/backend/api/client/opts"
	"project/backend/api/enum"
	"project/backend/api/model"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OsuClient is the client used to access all the communication with the osu! API.
// Requires osu! client ID and client secret to work.
type OsuClient struct {
	mu              sync.Mutex
	httpClient      *http.Client
	userCredentials model.UserCredentials
	loginExpiration int64
	token           model.Token
}

// NewClient creates new OsuClient.
// Client ID and client secret are needed to access the API.
func NewClient(clientID int, clientSecret string) (*OsuClient, error) {
	client := OsuClient{
		httpClient: &http.Client{Timeout: 20 * time.Second},
		userCredentials: model.UserCredentials{
			ClientID:     model.SensitiveInt(clientID),
			ClientSecret: model.SensitiveString(clientSecret),
			GrantType:    enum.GrantTypeClientCredentials,
			Scope:        enum.ScopePublic,
		},
	}

	err := client.login()
	if err != nil {
		return nil, err
	}

	return &client, nil
}

// doReq makes a request to the specified osu! API endpoint with a specified method and opts.
func (c *OsuClient) doReq(method string, endpoint enum.Endpoint, opts opts.Opts) ([]byte, error) {
	c.mu.Lock()
	if err := c.loginIfTokenExpired(); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	token := c.token.AccessToken
	c.mu.Unlock()

	req, err := buildRequest(endpoint, &token, method, opts)
	if err != nil {
		return nil, fmt.Errorf("create %s request to %s: %w", method, endpoint, err)
	}

	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, apierror.Network("osu!", err)
	}

	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, apierror.Status("osu!", res.StatusCode)
	}

	const maxProfileBytes = 8 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, maxProfileBytes+1))
	if err != nil {
		return nil, apierror.Network("osu!", err)
	}
	if len(body) > maxProfileBytes {
		return nil, apierror.New("INVALID_RESPONSE", "osu! returned too much player data. Please retry.")
	}

	return body, nil
}

// getReq is a GET request wrapper to the doReq function.
func (c *OsuClient) getReq(endpoint enum.Endpoint, opts opts.Opts) ([]byte, error) {
	return c.doReq(http.MethodGet, endpoint, opts)
}

// postReq is a POST request wrapper to the doReq function.
func (c *OsuClient) postReq(endpoint enum.Endpoint, opts opts.Opts) ([]byte, error) {
	return c.doReq(http.MethodPost, endpoint, opts)
}

// handleResponse handles the response of the OsuClient.doReq method.
// Unmarshalls the response body to the specified struct.
func handleResponse[T any](body []byte, err error) (*T, error) {
	if err != nil {
		return nil, err
	}

	var obj T
	err = json.Unmarshal(body, &obj)
	if err != nil {
		return nil, apierror.New("INVALID_RESPONSE", "osu! returned unreadable player data. Please retry.")
	}

	return &obj, nil
}

// addQueryParams adds query parameters to the URL values.
func addQueryParams(req *http.Request, params map[string]any) {
	query := req.URL.Query()
	for k, v := range params {
		val := reflect.ValueOf(v)
		if val.Kind() == reflect.Slice {
			for i := range val.Len() {
				query.Add(k, fmt.Sprintf("%v", val.Index(i).Interface()))
			}
		} else {
			query.Add(k, fmt.Sprintf("%v", v))
		}
	}

	req.URL.RawQuery = query.Encode()
}

// addHeaders adds required headers to the request.
func addHeaders(req *http.Request, accessToken *model.SensitiveString) {
	req.Header.Add("Authorization", "Bearer "+accessToken.GetActualValue())
	req.Header.Add("Content-Type", "application/json")
}

// buildRequest builds a request with the supplied opts that implement the opts.Opts interface.
func buildRequest(endpoint enum.Endpoint, accessToken *model.SensitiveString, method string, opts opts.Opts) (*http.Request, error) {
	var reqURL string
	pathParams := make(map[int]any)
	queryParams := make(map[string]any)
	bodyParams := make(map[string]any)

	if opts != nil {
		if err := handleOpts(pathParams, queryParams, bodyParams, opts); err != nil {
			return nil, err
		}
	}

	sortedPathParams := sortPathParams(pathParams)
	for i, value := range sortedPathParams {
		sortedPathParams[i] = url.PathEscape(fmt.Sprint(value))
	}
	reqURL = fmt.Sprintf(endpoint.String(), sortedPathParams...)
	marshalledBody, err := json.Marshal(bodyParams)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(method, enum.BaseEndpointOsu.String()+reqURL, bytes.NewReader(marshalledBody))
	if err != nil {
		return nil, err
	}

	addHeaders(req, accessToken)
	addQueryParams(req, queryParams)

	return req, nil
}

// sortPathParams sorts path parameters by key. A slice of path parameters is returned.
func sortPathParams(pathParams map[int]any) []any {
	sorted := make([]any, len(pathParams))
	for i := range len(pathParams) {
		sorted[i] = pathParams[i]
	}
	return sorted
}

// handleOpts handles opts provided by the user.
// reflect package is used to access pre-defined struct tags and parse them. Then, the value is routed into the correct
// map based on previously mentioned struct tags.
func handleOpts(pathParams map[int]any, queryParams map[string]any, bodyParams map[string]any, opt opts.Opts) error {
	if err := opt.Valid(); err != nil {
		return err
	}

	reflectValue := reflect.ValueOf(opt)
	reflectType := reflect.TypeOf(opt)

	for i := range reflectType.NumField() {
		field := reflectType.Field(i)
		param := field.Tag.Get("param")
		index, err := strconv.ParseInt(field.Tag.Get("index"), 10, 0)
		if err != nil {
			// Index is not set on the field.
			index, err = 0, nil
		}

		var value any
		paramSplit := strings.Split(param, ",")
		vField := reflectValue.Field(i)
		if !vField.IsZero() {
			if vField.Kind() == reflect.Ptr && !vField.IsNil() {
				value = vField.Elem().Interface()
			} else {
				value = vField.Interface()
			}
		} else if _, exists := pathParams[int(index)]; paramSplit[0] == "path" && !exists {
			value = ""
		}

		if value != nil {
			switch paramSplit[0] {
			case "query":
				switch v := value.(type) {
				case opts.Cursor:
					for x, y := range v {
						queryParams[fmt.Sprintf("cursor[%v]", x)] = y
					}
					continue
				default:
					queryParams[paramSplit[1]] = value
					continue
				}
			case "body":
				bodyParams[paramSplit[1]] = value
				continue
			case "path":
				pathParams[int(index)] = value
				continue
			default:
				return fmt.Errorf("unable to correctly parse struct tags")
			}
		}
	}

	return nil
}
