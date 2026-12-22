export const sources={any:"Все источники",chatzone:"Чатзон",email:"Почта",jira:"JIT",calendar:"Календарь"};
const fields={title:"Заголовок",body:"Текст",scope:"Область",classification:"Категория"};
const chat={author_name:"Имя автора",channel:"Название канала",channel_type:"Тип чата",is_reply:"Ответ в треде",
  is_mention:"Меня упомянули",member_of:"Участие автора"};
const mail={subject:"Тема или текст",account:"Учётная запись"};
export function fieldChoices(source:string,action:string){
  const options:Record<string,string>={...fields,...(source==="chatzone"?{}:{sender:"Отправитель"}),
    ...(["email","any"].includes(source)?mail:{}),...(["chatzone","any"].includes(source)?chat:{})};
  if(action!=="skill")delete options.member_of;
  return options;
}
export const eq={equals:"равно",not_equals:"не равно"};
export const ops={...eq,in:"из списка",contains:"содержит",not_contains:"не содержит",starts:"начинается с",ends:"заканчивается на"};
const yesNo={true:"Да",false:"Нет"};
export const enums:Record<string,Record<string,string>>={is_reply:yesNo,is_mention:yesNo,
  channel_type:{direct:"Директ",open:"Публичный канал",private:"Закрытый канал",group:"Групповой чат"},
  scope:{work:"Работа",personal:"Личное"},classification:{unclassified:"Без категории",task:"Задача",event:"Событие",idea:"Идея",reference:"Справка",ignore:"Игнор"}};

const conditionFields:Record<string,string>={...fields,...mail,...chat,channel_id:"ID канала",sender:"Отправитель",repository:"Проект",review:"Одна ссылка на MR"};
export function conditionLabel(c:{field:string;op:string;value:string}){
  const op=c.field==="member_of" && c.op==="equals"?"в канале":ops[c.op as keyof typeof ops]??c.op;
  const values=c.field==="review"?yesNo:enums[c.field];
  const value=(values as Record<string,string>|undefined)?.[c.value]??c.value;
  return [conditionFields[c.field]??c.field,op,value].join(" ");
}
