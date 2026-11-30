package app

import (
 "context"
 "encoding/json"
 "errors"
 "net/http"
 "os"
 "regexp"

 "github.com/cryol/cryol-asset-management/apps/server/internal/database"
 "github.com/jackc/pgx/v5/pgxpool"
)

type organizationContextKey struct{}
type OrganizationOption struct {
 ID string `json:"id"`
 Slug string `json:"slug"`
 Name string `json:"name"`
}

func requestOrganization(r *http.Request) string {
 slug,_:=r.Context().Value(organizationContextKey{}).(string)
 return slug
}
func cookieName(r *http.Request) string {
 slug:=requestOrganization(r)
 if slug=="" || slug=="default" { return sessionCookie }
 return sessionCookie+"_"+slug
}

// OrganizationRouter binds each handler and connection pool to one configured
// organization. A caller-selected slug is only a routing hint, never authorization.
func OrganizationRouter(ctx context.Context,url string,defaultPool *pgxpool.Pool,build func(*pgxpool.Pool) http.Handler) (http.Handler,func(),error) {
 var defaultID,name string
 if err:=defaultPool.QueryRow(ctx,"SELECT id::text,name FROM organization WHERE slug='default'").Scan(&defaultID,&name); err!=nil { return nil,nil,err }
 options:=[]OrganizationOption{{ID:defaultID,Slug:"default",Name:name}}
 if path:=os.Getenv("CRYOL_ORGANIZATIONS_FILE"); path!="" {
  raw,err:=os.ReadFile(path); if err!=nil { return nil,nil,errors.New("cannot read CRYOL_ORGANIZATIONS_FILE") }
  var extra []OrganizationOption
  if len(raw)>32768 || json.Unmarshal(raw,&extra)!=nil || len(extra)>15 { return nil,nil,errors.New("organizations file must contain at most 15 additional organizations") }
  options=append(options,extra...)
 }
 pools:=[]*pgxpool.Pool{}
 closeAll:=func(){for _,p:=range pools {p.Close()}}
 handlers:=map[string]http.Handler{}
 ids:=map[string]bool{}
 for i,option:=range options {
  if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`).MatchString(option.Slug) || handlers[option.Slug]!=nil || ids[option.ID] { closeAll();return nil,nil,errors.New("organization identifiers and slugs must be valid and unique") }
  ids[option.ID]=true
  pool:=defaultPool
  if i>0 {
   var err error
   pool,err=database.OpenOrganization(ctx,url,option.ID)
   if err!=nil {closeAll();return nil,nil,err}
   pools=append(pools,pool)
  }
  if err:=database.ValidateRuntimeRole(ctx,pool);err!=nil {closeAll();return nil,nil,err}
  var actualSlug,actualName string
  if err:=pool.QueryRow(ctx,"SELECT slug,name FROM organization WHERE id=cryol_organization_id()").Scan(&actualSlug,&actualName);err!=nil || actualSlug!=option.Slug {closeAll();return nil,nil,errors.New("organization configuration does not match the database")}
  options[i].Name=actualName
  handlers[option.Slug]=build(pool)
 }
 catalog:=make([]map[string]string,0,len(options))
 for _,option:=range options {catalog=append(catalog,map[string]string{"slug":option.Slug,"name":option.Name})}
 handler:=http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path=="/api/v1/system/organizations" && r.Method==http.MethodGet {reply(w,200,map[string]any{"items":catalog});return}
  slug:=r.Header.Get("X-Cryol-Organization")
  if slug=="" {slug="default"}
  next,ok:=handlers[slug]
  if !ok {fail(w,r,404,"ORGANIZATION_NOT_FOUND","This organization is unavailable.");return}
  w.Header().Add("Vary","X-Cryol-Organization")
  next.ServeHTTP(w,r.WithContext(context.WithValue(r.Context(),organizationContextKey{},slug)))
 })
 return handler,closeAll,nil
}
