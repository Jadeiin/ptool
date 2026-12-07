package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Noooste/azuretls-client"

	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
)

type Client struct {
	Diagnostics
	HTTP *http.Client
}

// NewHTTPClient returns an *http.Client honoring an explicit proxy override.
// Empty or "env" reuses http.DefaultTransport (environment proxies); "none" disables proxies.
func NewHTTPClient(proxy string, timeout time.Duration) (*http.Client, error) {
	if proxy == "" || proxy == constants.ENV_PROXY {
		if timeout == 0 {
			return http.DefaultClient, nil
		}
		client := *http.DefaultClient
		client.Timeout = timeout
		return &client, nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy == constants.NONE {
		transport.Proxy = nil
	} else {
		proxyURL, err := url.Parse(proxy)
		if err != nil {
			return nil, fmt.Errorf("failed to parse proxy %s: %w", proxy, err)
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}, nil
}

type AzureSession struct {
	*azuretls.Session
	Diagnostics Diagnostics
}

func (d Diagnostics) HttpRequest(req *http.Request, client *http.Client) (res *http.Response, err error) {
	if client == nil {
		client = http.DefaultClient
	}
	d.LogHttpRequest(req)
	res, err = client.Do(req)
	d.LogHttpResponse(res, err)
	return res, err
}

func (d Diagnostics) FetchJson(url string, v any, client *http.Client, header http.Header) error {
	res, _, err := d.FetchUrl(url, client, header)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	d.LogHttpResponseBody(res, body)
	return json.Unmarshal(body, v)
}

func (d Diagnostics) FetchUrl(url string, client *http.Client, header http.Header) (*http.Response, http.Header, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, nil, err
	}
	if header != nil {
		req.Header = header
	}
	d.LogHttpRequest(req)
	res, err := client.Do(req)
	d.LogHttpResponse(res, err)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch url: %w", err)
	}
	if res.StatusCode != 200 {
		defer res.Body.Close()
		return nil, res.Header, fmt.Errorf("failed to fetch url: status=%d", res.StatusCode)
	}
	return res, res.Header, nil
}

func FetchJsonWithAzuretls(url string, v any, client *AzureSession,
	cookie string, ua string, headers [][]string) error {
	res, _, err := FetchUrlWithAzuretls(client.Context(), url, client, cookie, ua, headers)
	if err != nil {
		return err
	}
	err = json.Unmarshal(res.Body, &v)
	return err
}

// If http response status is not 200, it return the response, header and an error
func FetchUrlWithAzuretls(ctx context.Context, url string, client *AzureSession,
	cookie string, ua string, headers [][]string) (*azuretls.Response, http.Header, error) {
	req := &azuretls.Request{
		Method:         http.MethodGet,
		Url:            url,
		OrderedHeaders: GetHttpReqHeaders(headers, cookie, ua),
	}
	req.SetContext(ctx)
	client.Diagnostics.LogAzureHttpRequest(req)
	res, err := DoAzureRequest(client, req)
	client.Diagnostics.LogAzureHttpResponse(res, err)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch url: %w", err)
	}
	if res.StatusCode != 200 {
		return res, http.Header(res.Header), fmt.Errorf("failed to fetch url: status=%d", res.StatusCode)
	}
	return res, http.Header(res.Header), nil
}

// DoAzureRequest sends a request through a site session and reads its response body.
func DoAzureRequest(client *AzureSession, req *azuretls.Request) (*azuretls.Response, error) {
	ctx := req.Context()
	if ctx == nil {
		ctx = client.Context()
	}
	timeout := req.TimeOut
	if timeout == 0 {
		timeout = client.TimeOut
	}
	// AzureTLS omits its body deadline when the caller reads RawBody.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req.SetContext(ctx)
	req.IgnoreBody = true

	response, err := client.Do(req)
	if err != nil {
		return response, err
	}
	response.IgnoreBody = false
	// A bodyless response can still carry Content-Encoding metadata.
	if response.ContentLength == 0 || strings.EqualFold(req.Method, http.MethodHead) ||
		response.StatusCode == http.StatusNoContent || response.StatusCode == http.StatusNotModified {
		_ = response.CloseBody()
		return response, nil
	}
	response.Body, err = response.ReadBody(response.RawBody, response.Header.Get("Content-Encoding"))
	return response, err
}

func (d Diagnostics) PostUrlForJson(url string, data url.Values, v any, header http.Header, client *http.Client) error {
	reqBody := data.Encode()
	req, err := http.NewRequest("POST", url, strings.NewReader(reqBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for key := range header {
		req.Header[key] = header[key]
	}
	d.LogHttpRequesyBody(req, []byte(reqBody))
	res, err := d.HttpRequest(req, client)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	d.LogHttpResponseBody(res, body)
	if res.StatusCode != 200 {
		return fmt.Errorf("PostUrlForJson response error: status=%d", res.StatusCode)
	}
	err = json.Unmarshal(body, v)
	return err
}

func (d Diagnostics) PostAndFetchJson(url string, reqBody any, resBody any, header http.Header, client *http.Client) (err error) {
	reqData, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("failed to marshal json: %w", err)
	}
	req, err := http.NewRequest("POST", url, bytes.NewReader(reqData))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for key := range header {
		req.Header[key] = header[key]
	}
	d.LogHttpRequesyBody(req, reqData)
	res, err := d.HttpRequest(req, client)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("PostAndFetchJson response error: status=%d", res.StatusCode)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	d.LogHttpResponseBody(res, body)
	err = json.Unmarshal(body, resBody)
	return err
}

func GetHttpReqHeaders(headers [][]string, cookie string, ua string) azuretls.OrderedHeaders {
	allHeaders := [][]string{}
	effectiveHeaders := [][]string{}
	headerIndexs := map[string]int{}
	allHeaders = append(allHeaders, headers...)
	if cookie != "" {
		allHeaders = append(allHeaders, []string{"Cookie", cookie})
	}
	if ua != "" {
		allHeaders = append(allHeaders, []string{"User-Agent", ua})
	}
	for _, header := range allHeaders {
		headerLowerCase := strings.ToLower(header[0])
		if index, ok := headerIndexs[headerLowerCase]; ok {
			effectiveHeaders[index] = []string{header[0], header[1]}
			if header[1] == "" {
				delete(headerIndexs, headerLowerCase)
			}
		} else if header[1] != "" {
			effectiveHeaders = append(effectiveHeaders, []string{header[0], header[1]})
			headerIndexs[headerLowerCase] = len(effectiveHeaders) - 1
		}
	}
	orderedHeaders := azuretls.OrderedHeaders{}
	for _, header := range effectiveHeaders {
		if header[1] == "" || header[1] == util.HTTP_HEADER_PLACEHOLDER {
			continue
		}
		orderedHeaders = append(orderedHeaders, header)
	}
	return orderedHeaders
}

// Upload file to server, then extract the "file url" from server response.
// fileFieldname default to "file". responseUrlField default to "url".
func PostUploadFileForUrl(client *AzureSession, url string, filename string, file io.Reader, fileFieldname string,
	additionalFields url.Values, headers [][]string, responseUrlField string) (fileUrl string, err error) {
	if responseUrlField == "" {
		responseUrlField = "url"
	}
	response, err := PostUploadFile(client, url, filename, file, fileFieldname, additionalFields, headers)
	if err != nil {
		return "", err
	}
	var res map[string]any
	err = json.Unmarshal(response.Body, &res)
	if err != nil || res == nil {
		return "", fmt.Errorf("failed to parse response as json: %w", err)
	}
	fields := strings.Split(responseUrlField, ".")
	for i := 0; i < len(fields)-1; i++ {
		if obj, ok := res[fields[i]].(map[string]any); !ok {
			return "", fmt.Errorf("result %q field is not a obj", fields[i])
		} else {
			res = obj
		}
	}
	if str, ok := res[fields[len(fields)-1]].(string); !ok || str == "" {
		return "", fmt.Errorf("result %q field is not a string", fields[len(fields)-1])
	} else {
		return str, nil
	}
}

// Common func for uploading image or other file to public server using post + multipart/form-data request.
// fileFieldname is the field name of file binary in post data, default to "file".
// If file is nil, open and read from filename instead.
// If file is not nil, filename is only used to derive mime and can be a dummy name.
func PostUploadFile(client *AzureSession, url string, filename string, file io.Reader, fileFieldname string,
	additionalFields url.Values, headers [][]string) (res *azuretls.Response, err error) {
	if fileFieldname == "" {
		fileFieldname = "file"
	}
	body := new(bytes.Buffer)
	mp := multipart.NewWriter(body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`,
		util.EscapeQuotes(fileFieldname), util.EscapeQuotes(filepath.Base(filename))))
	h.Set("Content-Type", mime.TypeByExtension(filepath.Ext(filename)))
	filePartWriter, err := mp.CreatePart(h)
	if err != nil {
		return nil, err
	}
	if file == nil {
		f, err := os.Open(filename)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		file = f
	}
	if _, err = io.Copy(filePartWriter, file); err != nil {
		return nil, err
	}
	for field := range additionalFields {
		mp.WriteField(field, additionalFields.Get(field))
	}
	mp.Close()
	bodyData := body.Bytes()
	req := &azuretls.Request{
		Url:    url,
		Method: http.MethodPost,
		Body:   bodyData,
		OrderedHeaders: [][]string{
			{"Content-Type", mp.FormDataContentType()},
		},
	}
	req.OrderedHeaders = append(req.OrderedHeaders, headers...)
	client.Diagnostics.LogAzureHttpRequest(req)
	client.Diagnostics.LogAzureHttpRequesyBody(req, bodyData)
	res, err = DoAzureRequest(client, req)
	client.Diagnostics.LogAzureHttpResponse(res, err)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		return res, fmt.Errorf("status=%d", res.StatusCode)
	}
	return res, nil
}
